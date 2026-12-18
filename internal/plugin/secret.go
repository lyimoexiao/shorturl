package plugin

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const secretAssociatedData = "shorturl:plugin-secrets:v1"

type SecretCipher struct {
	key []byte
}

func LoadSecretCipher(dataDir, envKey string) (*SecretCipher, error) {
	if strings.TrimSpace(envKey) != "" {
		key, err := decodeSecretKey(envKey)
		if err != nil {
			return nil, fmt.Errorf("SHORTURL_SECRET_KEY is invalid: %w", err)
		}
		return &SecretCipher{key: key}, nil
	}
	path := filepath.Join(dataDir, "secret.key")
	if data, err := os.ReadFile(path); err == nil {
		key, decodeErr := decodeSecretKey(string(data))
		if decodeErr != nil {
			return nil, fmt.Errorf("secret key file is invalid: %w", decodeErr)
		}
		return &SecretCipher{key: key}, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read secret key: %w", err)
	}

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate secret key: %w", err)
	}
	encoded := hex.EncodeToString(key) + "\n"
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil, fmt.Errorf("read secret key: %w", readErr)
			}
			decoded, decodeErr := decodeSecretKey(string(data))
			if decodeErr != nil {
				return nil, fmt.Errorf("secret key file is invalid: %w", decodeErr)
			}
			return &SecretCipher{key: decoded}, nil
		}
		return nil, fmt.Errorf("create secret key: %w", err)
	}
	if _, err := file.WriteString(encoded); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("write secret key: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close secret key: %w", err)
	}
	return &SecretCipher{key: key}, nil
}

func decodeSecretKey(value string) ([]byte, error) {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "hex:") {
		trimmed = strings.TrimPrefix(trimmed, "hex:")
	}
	if decoded, err := hex.DecodeString(trimmed); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if decoded, err := encoding.DecodeString(trimmed); err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	if len(trimmed) == 32 {
		return []byte(trimmed), nil
	}
	return nil, fmt.Errorf("must be 32 bytes encoded as hex or base64")
}

func (c *SecretCipher) Encrypt(values map[string]string) (string, error) {
	if len(values) == 0 {
		return "", nil
	}
	plaintext, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("encode secrets: %w", err)
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create GCM: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, []byte(secretAssociatedData))
	payload := append(nonce, sealed...)
	return "v1:" + base64.StdEncoding.EncodeToString(payload), nil
}

func (c *SecretCipher) Decrypt(value string) (map[string]string, error) {
	if strings.TrimSpace(value) == "" {
		return map[string]string{}, nil
	}
	if !strings.HasPrefix(value, "v1:") {
		return nil, fmt.Errorf("unsupported secret format")
	}
	payload, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "v1:"))
	if err != nil {
		return nil, fmt.Errorf("decode secrets: %w", err)
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	if len(payload) < gcm.NonceSize() {
		return nil, fmt.Errorf("secret payload is truncated")
	}
	nonce := payload[:gcm.NonceSize()]
	ciphertext := payload[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(secretAssociatedData))
	if err != nil {
		return nil, fmt.Errorf("decrypt secrets: %w", err)
	}
	var values map[string]string
	if err := json.Unmarshal(plaintext, &values); err != nil {
		return nil, fmt.Errorf("decode decrypted secrets: %w", err)
	}
	if values == nil {
		values = map[string]string{}
	}
	return values, nil
}
