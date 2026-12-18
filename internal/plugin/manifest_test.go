package plugin

import (
	"encoding/json"
	"strings"
	"testing"
)

func validTestManifest() Manifest {
	minimum := 100.0
	maximum := 3000.0
	return Manifest{
		ManifestVersion:          ManifestVersion,
		ID:                       "test.plugin",
		Name:                     "Test Plugin",
		Version:                  "1.2.3",
		APIVersion:               APIVersion,
		Runtime:                  "wasm",
		Entrypoint:               "plugin.wasm",
		Extensions:               []string{"target.resolve"},
		Permissions:              []string{"http.request", "secrets.read"},
		AllowedHostFields:        []string{"base_url"},
		AllowPrivateNetworkField: "allow_private_networks",
		ConfigFields: []Field{
			{Key: "base_url", Label: "Base URL", Type: "string", Format: "uri", Required: true},
			{Key: "username", Label: "Username", Type: "string", Required: true},
			{Key: "password", Label: "Password", Type: "string", Secret: true, Required: true},
			{Key: "timeout", Label: "Timeout", Type: "integer", Default: float64(2000), Min: &minimum, Max: &maximum},
			{Key: "allow_private_networks", Label: "Allow private networks", Type: "boolean", Default: false},
		},
		TargetFields: []Field{
			{Key: "path", Label: "Path", Type: "string", Required: true, Pattern: `^/.*`},
		},
		Limits: Limits{TimeoutMS: 2000, MemoryMB: 64},
	}
}

func normalizedTestManifest(t *testing.T) Manifest {
	t.Helper()
	manifest := validTestManifest()
	if err := NormalizeManifest(&manifest); err != nil {
		t.Fatalf("NormalizeManifest returned error: %v", err)
	}
	return manifest
}

func TestParseManifestRejectsUnknownField(t *testing.T) {
	encoded, err := json.Marshal(validTestManifest())
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	document["unexpected"] = true
	encoded, _ = json.Marshal(document)
	if _, err := ParseManifest(encoded); err == nil {
		t.Fatal("expected unknown manifest field to be rejected")
	}
}

func TestNormalizeManifestRequiresRestrictedHTTP(t *testing.T) {
	manifest := validTestManifest()
	manifest.Permissions = []string{"secrets.read"}
	if err := NormalizeManifest(&manifest); err == nil || !strings.Contains(err.Error(), "http.request") {
		t.Fatalf("expected http.request requirement error, got %v", err)
	}

	manifest = validTestManifest()
	manifest.AllowedHostFields = nil
	if err := NormalizeManifest(&manifest); err == nil {
		t.Fatal("expected missing host allowlist to be rejected")
	}
}

func TestNormalizeManifestDerivesSecretFields(t *testing.T) {
	manifest := normalizedTestManifest(t)
	if len(manifest.SecretFields) != 1 || manifest.SecretFields[0] != "password" {
		t.Fatalf("unexpected secret fields: %#v", manifest.SecretFields)
	}
	if manifest.Limits.MaxHTTPResponseBytes == 0 || manifest.Limits.MaxVarBytes == 0 {
		t.Fatalf("expected default limits to be filled: %+v", manifest.Limits)
	}
}

func TestNormalizeManifestLimitsFieldGroups(t *testing.T) {
	manifest := validTestManifest()
	for index := 0; index <= maxManifestFields; index++ {
		manifest.TargetFields = append(manifest.TargetFields, Field{
			Key:   "extra_" + string(rune('a'+index%26)) + string(rune('a'+index/26)),
			Label: "Extra",
			Type:  "string",
		})
	}
	if err := NormalizeManifest(&manifest); err == nil {
		t.Fatal("expected oversized field group to be rejected")
	}
}

func TestValidateConfigValuesAndStringConfig(t *testing.T) {
	manifest := normalizedTestManifest(t)
	config := ApplyDefaults(manifest.ConfigFields, map[string]any{})
	if config["timeout"] != float64(2000) || config["allow_private_networks"] != false {
		t.Fatalf("unexpected defaults: %#v", config)
	}
	config["base_url"] = "https://example.com/openlist"
	config["username"] = "member"
	if err := ValidateConfigValues(manifest.ConfigFields, config, map[string]bool{"password": true}); err != nil {
		t.Fatalf("expected valid config without secret, got %v", err)
	}
	config["base_url"] = "ftp://example.com"
	if err := ValidateConfigValues(manifest.ConfigFields, config, map[string]bool{"password": true}); err == nil {
		t.Fatal("expected invalid URI to be rejected")
	}
	config["base_url"] = "https://example.com/openlist"
	config["timeout"] = float64(99999)
	if err := ValidateConfigValues(manifest.ConfigFields, config, map[string]bool{"password": true}); err == nil {
		t.Fatal("expected numeric bound to be enforced")
	}
	config["timeout"] = float64(1500)
	config["allow_private_networks"] = true
	text := StringConfig(manifest.ConfigFields, config)
	if text["timeout"] != "1500" || text["allow_private_networks"] != "true" {
		t.Fatalf("unexpected string config: %#v", text)
	}
	targets := ApplyDefaults(manifest.TargetFields, map[string]any{"path": "relative"})
	if err := ValidateConfigValues(manifest.TargetFields, targets, nil); err == nil {
		t.Fatal("expected target pattern mismatch")
	}
}
