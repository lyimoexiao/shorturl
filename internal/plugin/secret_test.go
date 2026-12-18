package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretCipherRoundTripAndWrongKey(t *testing.T) {
	first, err := LoadSecretCipher("", strings.Repeat("a", 32))
	if err != nil {
		t.Fatalf("load first cipher: %v", err)
	}
	second, err := LoadSecretCipher("", strings.Repeat("b", 32))
	if err != nil {
		t.Fatalf("load second cipher: %v", err)
	}
	encrypted, err := first.Encrypt(map[string]string{"password": "correct horse battery staple"})
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !strings.HasPrefix(encrypted, "v1:") || strings.Contains(encrypted, "correct horse") {
		t.Fatalf("unexpected ciphertext: %s", encrypted)
	}
	decrypted, err := first.Decrypt(encrypted)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if decrypted["password"] != "correct horse battery staple" {
		t.Fatalf("unexpected decrypted value: %#v", decrypted)
	}
	if _, err := second.Decrypt(encrypted); err == nil {
		t.Fatal("expected decryption with another key to fail")
	}
}

func TestLoadSecretCipherCreatesAndReloadsFile(t *testing.T) {
	dataDir := t.TempDir()
	first, err := LoadSecretCipher(dataDir, "")
	if err != nil {
		t.Fatalf("create secret cipher: %v", err)
	}
	info, err := os.Stat(filepath.Join(dataDir, "secret.key"))
	if err != nil {
		t.Fatalf("stat secret file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("unexpected secret file mode: %o", info.Mode().Perm())
	}
	encrypted, err := first.Encrypt(map[string]string{"token": "value"})
	if err != nil {
		t.Fatalf("encrypt with generated key: %v", err)
	}
	reloaded, err := LoadSecretCipher(dataDir, "")
	if err != nil {
		t.Fatalf("reload secret cipher: %v", err)
	}
	decrypted, err := reloaded.Decrypt(encrypted)
	if err != nil || decrypted["token"] != "value" {
		t.Fatalf("unexpected reload result: %#v, %v", decrypted, err)
	}
	if _, err := LoadSecretCipher("", "too-short"); err == nil {
		t.Fatal("expected invalid environment key to be rejected")
	}
}
