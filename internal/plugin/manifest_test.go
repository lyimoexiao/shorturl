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
		RuleFields: []Field{
			{Key: "country_codes", Label: "Countries", Type: "string"},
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

	manifest = validTestManifest()
	for index := 0; index <= maxManifestFields; index++ {
		manifest.RuleFields = append(manifest.RuleFields, Field{
			Key:   "rule_" + string(rune('a'+index%26)) + string(rune('a'+index/26)),
			Label: "Rule",
			Type:  "string",
		})
	}
	if err := NormalizeManifest(&manifest); err == nil {
		t.Fatal("expected oversized rule field group to be rejected")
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

func intPointer(value int) *int {
	return &value
}

func listTestManifest() Manifest {
	return Manifest{
		ManifestVersion:          ManifestVersion,
		ID:                       "test.list",
		Name:                     "List Plugin",
		Version:                  "1.0.0",
		APIVersion:               APIVersion,
		Runtime:                  "wasm",
		Entrypoint:               "plugin.wasm",
		Extensions:               []string{"target.resolve", "http.handle", "domain.registry"},
		Permissions:              []string{"http.request", "secrets.read", "links.write"},
		AllowedHostFields:        []string{"instances.base_url"},
		AllowPrivateNetworkField: "allow_private_networks",
		ConfigFields: []Field{
			{
				Key:          "instances",
				Label:        "Instances",
				Type:         "list",
				Required:     true,
				MinItems:     intPointer(1),
				MaxItems:     intPointer(4),
				ItemKeyField: "id",
				ItemFields: []Field{
					{Key: "id", Label: "ID", Type: "string", Required: true, Pattern: `^[a-z0-9.-]+$`},
					{Key: "base_url", Label: "Base URL", Type: "string", Format: "uri", Required: true},
					{Key: "password", Label: "password", Type: "string", Secret: true, Required: true},
				},
			},
			{
				Key:          "domains",
				Label:        "Domains",
				Type:         "list",
				Required:     true,
				MinItems:     intPointer(1),
				ItemKeyField: "domain",
				ItemFields: []Field{
					{Key: "domain", Label: "Domain", Type: "string", Required: true},
				},
			},
			{Key: "allow_private_networks", Label: "Allow private networks", Type: "boolean", Default: false},
		},
		TargetFields: []Field{
			{Key: "path", Label: "Path", Type: "string", Required: true, Pattern: `^/.*`},
		},
		AdminPages: []AdminPage{
			{Key: "overview", Title: "Overview", Route: "/", Menu: true},
		},
		Limits: Limits{TimeoutMS: 2000, MemoryMB: 64},
	}
}

func TestNormalizeManifestSupportsListFieldsAndNewExtensions(t *testing.T) {
	manifest := listTestManifest()
	if err := NormalizeManifest(&manifest); err != nil {
		t.Fatalf("NormalizeManifest returned error: %v", err)
	}
	if !manifest.HasExtension("http.handle") || !manifest.HasExtension("domain.registry") {
		t.Fatalf("extensions were not preserved: %#v", manifest.Extensions)
	}
	if len(manifest.AdminPages) != 1 || manifest.AdminPages[0].Route != "/" {
		t.Fatalf("unexpected admin pages: %#v", manifest.AdminPages)
	}
	if len(manifest.SecretFields) != 0 {
		t.Fatalf("nested secret fields should not be listed as static secret paths: %#v", manifest.SecretFields)
	}
}

func TestNormalizeManifestEnforcesExtensionContracts(t *testing.T) {
	withoutHandler := listTestManifest()
	withoutHandler.Extensions = []string{"target.resolve", "domain.registry"}
	if err := NormalizeManifest(&withoutHandler); err == nil || !strings.Contains(err.Error(), "admin_pages") {
		t.Fatalf("expected admin_pages to require http.handle, got %v", err)
	}

	withoutDomains := listTestManifest()
	withoutDomains.ConfigFields = withoutDomains.ConfigFields[:1]
	if err := NormalizeManifest(&withoutDomains); err == nil || !strings.Contains(err.Error(), "domain.registry") {
		t.Fatalf("expected domain.registry to require domains list, got %v", err)
	}

	challengeWithoutGuard := validTestManifest()
	challengeWithoutGuard.Extensions = []string{"target.resolve", "challenge.verify"}
	challengeWithoutGuard.Permissions = append(challengeWithoutGuard.Permissions, "request.read")
	if err := NormalizeManifest(&challengeWithoutGuard); err == nil || !strings.Contains(err.Error(), "challenge.verify") {
		t.Fatalf("expected challenge.verify to require request.guard, got %v", err)
	}

	badHost := validTestManifest()
	badHost.Permissions = []string{"http.request", "secrets.read"}
	badHost.AllowedHosts = []string{"https://example.com/path"}
	if err := NormalizeManifest(&badHost); err == nil {
		t.Fatal("expected allowed_hosts with path to be rejected")
	}
}

func TestNormalizeManifestSupportsRuleEvaluation(t *testing.T) {
	manifest := Manifest{
		ManifestVersion: ManifestVersion,
		ID:              "test.rule",
		Name:            "Rule Plugin",
		Version:         "1.0.0",
		APIVersion:      APIVersion,
		Runtime:         "wasm",
		Entrypoint:      "plugin.wasm",
		Extensions:      []string{"rule.evaluate"},
		Permissions:     []string{"request.read"},
		ConfigFields:    []Field{},
		TargetFields:    []Field{},
		RuleFields:      []Field{{Key: "country_codes", Label: "Countries", Type: "string"}},
		Limits:          Limits{TimeoutMS: 2000, MemoryMB: 64},
	}
	if err := NormalizeManifest(&manifest); err != nil {
		t.Fatalf("expected rule.evaluate manifest to be valid, got %v", err)
	}
	if len(manifest.RuleFields) != 1 || !manifest.HasExtension("rule.evaluate") {
		t.Fatalf("unexpected rule plugin manifest: %+v", manifest)
	}

	withoutRead := manifest
	withoutRead.Permissions = []string{}
	if err := NormalizeManifest(&withoutRead); err == nil || !strings.Contains(err.Error(), "rule.evaluate") {
		t.Fatalf("expected rule.evaluate to require request.read, got %v", err)
	}

	secretRuleField := manifest
	secretRuleField.Permissions = []string{"request.read", "secrets.read"}
	secretRuleField.RuleFields = []Field{{Key: "token", Label: "Token", Type: "string", Secret: true}}
	if err := NormalizeManifest(&secretRuleField); err == nil || !strings.Contains(err.Error(), "cannot be a secret") {
		t.Fatalf("expected secret rule field to be rejected, got %v", err)
	}

	ruleOnlyChallenge := manifest
	ruleOnlyChallenge.Extensions = []string{"challenge.verify", "rule.evaluate"}
	if err := NormalizeManifest(&ruleOnlyChallenge); err != nil {
		t.Fatalf("expected challenge.verify to work with rule.evaluate, got %v", err)
	}
}

func TestValidateConfigAllowsEmptyOptionalScalars(t *testing.T) {
	manifest := validTestManifest()
	manifest.ConfigFields = append(manifest.ConfigFields,
		Field{Key: "optional_text", Label: "Optional text", Type: "string"},
		Field{Key: "optional_select", Label: "Optional select", Type: "select", Options: []FieldOption{{Label: "A", Value: "a"}}},
	)
	config := ApplyDefaults(manifest.ConfigFields, map[string]any{})
	config["base_url"] = "https://example.com"
	config["username"] = "member"
	config["optional_text"] = ""
	config["optional_select"] = ""
	if err := ValidateConfigValues(manifest.ConfigFields, config, map[string]bool{"password": true}); err != nil {
		t.Fatalf("expected empty optional scalars to pass validation, got %v", err)
	}
}
