package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lyimoexiao/shorturl/internal/cache"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/store"
)

func newTestPluginService(t *testing.T) (*Service, *store.Store, string) {
	t.Helper()
	dataDir := t.TempDir()
	database, err := store.Open(filepath.Join(dataDir, "shorturl.db"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	service, err := NewService(database, cache.New(time.Minute), dataDir, filepath.Join(dataDir, "plugins"), "")
	if err != nil {
		t.Fatalf("create plugin service: %v", err)
	}
	t.Cleanup(service.Close)
	return service, database, dataDir
}

func TestPluginLifecycleAndSecretHandling(t *testing.T) {
	service, database, dataDir := newTestPluginService(t)
	packageData := buildTestPackage(t, validTestManifest(), []byte("\x00asm\x01\x00\x00\x00"))
	view, err := service.Install(strings.NewReader(string(packageData)))
	if err != nil {
		t.Fatalf("install plugin: %v", err)
	}
	if view.ID != "test.plugin" || view.Enabled || view.SecretConfigured["password"] {
		t.Fatalf("unexpected installed view: %+v", view)
	}
	if _, err := service.Install(strings.NewReader(string(packageData))); err == nil {
		t.Fatal("expected duplicate install to fail")
	}

	secret := "plugin-secret-value"
	updated, err := service.UpdateConfig("test.plugin", map[string]any{
		"base_url":               "https://openlist.example.com",
		"username":               "service-account",
		"password":               secret,
		"allow_private_networks": false,
	}, nil, nil)
	if err != nil {
		t.Fatalf("update plugin config: %v", err)
	}
	if !updated.SecretConfigured["password"] {
		t.Fatal("expected secret to be reported as configured")
	}
	if _, leaked := updated.Config["password"]; leaked {
		t.Fatal("secret must not be exposed in plugin config")
	}
	var storedSecret model.PluginSecret
	if err := database.DB.Where("plugin_id = ?", "test.plugin").First(&storedSecret).Error; err != nil {
		t.Fatalf("load stored secret: %v", err)
	}
	if !strings.HasPrefix(storedSecret.Ciphertext, "v1:") || strings.Contains(storedSecret.Ciphertext, secret) {
		t.Fatal("secret was not stored as an encrypted payload")
	}
	loaded, err := service.loadSecrets("test.plugin")
	if err != nil || loaded["password"] != secret {
		t.Fatalf("unexpected decrypted secret: %#v, %v", loaded, err)
	}

	updated, err = service.UpdateConfig("test.plugin", map[string]any{
		"base_url": "https://openlist.example.com/openlist",
	}, nil, nil)
	if err != nil {
		t.Fatalf("update plugin config without secret: %v", err)
	}
	loaded, _ = service.loadSecrets("test.plugin")
	if loaded["password"] != secret || !updated.SecretConfigured["password"] {
		t.Fatal("blank secret field should preserve the existing secret")
	}
	if _, err := service.UpdateConfig("test.plugin", map[string]any{}, nil, []string{"password"}); err == nil {
		t.Fatal("expected required secret clearing to be rejected")
	}

	if err := service.Delete("test.plugin"); err != nil {
		t.Fatalf("delete plugin: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "plugins", "test.plugin")); !os.IsNotExist(err) {
		t.Fatalf("expected plugin package to be removed, got %v", err)
	}
}

func TestRuntimeContextRequiresPermission(t *testing.T) {
	manifest := normalizedTestManifest(t)
	context := map[string]any{"link_code": "demo", "client_ip": "203.0.113.10"}
	if got := runtimeContext(manifest, context); got != nil {
		t.Fatalf("expected context to be hidden without request.read: %#v", got)
	}
	manifest.Permissions = append(manifest.Permissions, "request.read")
	got := runtimeContext(manifest, context)
	if len(got) != len(context) || got["link_code"] != "demo" {
		t.Fatalf("unexpected permitted context: %#v", got)
	}
}

func TestValidateTargetForUserRejectsDisabledPlugin(t *testing.T) {
	service, _, _ := newTestPluginService(t)
	packageData := buildTestPackage(t, validTestManifest(), []byte("\x00asm\x01\x00\x00\x00"))
	if _, err := service.Install(strings.NewReader(string(packageData))); err != nil {
		t.Fatalf("install plugin: %v", err)
	}
	if _, err := service.ValidateTargetForUser("test.plugin", map[string]any{"path": "/demo.zip"}, true); err == nil {
		t.Fatal("expected disabled plugin target to be rejected")
	}
	if _, err := service.ResolveTarget(context.Background(), "test.plugin", map[string]any{"path": "/demo.zip"}, nil); err == nil {
		t.Fatal("expected disabled plugin resolution to be rejected")
	}
}

func ruleTestManifest() Manifest {
	return Manifest{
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
		RuleFields: []Field{
			{Key: "ua_contains", Label: "UA", Type: "string", Default: ""},
			{Key: "country_codes", Label: "Countries", Type: "string"},
		},
		Limits: Limits{TimeoutMS: 2000, MemoryMB: 64},
	}
}

func TestRulePluginAvailabilityAndValidation(t *testing.T) {
	service, database, _ := newTestPluginService(t)
	packageData := buildTestPackage(t, ruleTestManifest(), []byte("\x00asm\x01\x00\x00\x00"))
	if _, err := service.Install(strings.NewReader(string(packageData))); err != nil {
		t.Fatalf("install rule plugin: %v", err)
	}
	if _, err := service.ValidateRuleForUser("test.rule", map[string]any{}, true); err == nil {
		t.Fatal("expected disabled rule plugin to be rejected")
	}
	if _, err := service.EvaluateRule(context.Background(), "test.rule", nil, nil, nil); err == nil {
		t.Fatal("expected disabled rule plugin evaluation to fail")
	}

	if err := database.DB.Model(&model.Plugin{}).Where("id = ?", "test.rule").Updates(map[string]any{
		"enabled":       true,
		"member_usable": false,
		"status":        "ready",
	}).Error; err != nil {
		t.Fatalf("enable rule plugin: %v", err)
	}
	normalized, err := service.ValidateRuleForUser("test.rule", map[string]any{"country_codes": "CN,HK"}, true)
	if err != nil {
		t.Fatalf("validate rule config: %v", err)
	}
	if normalized["ua_contains"] != "" || normalized["country_codes"] != "CN,HK" {
		t.Fatalf("unexpected normalized rule config: %#v", normalized)
	}
	if _, err := service.ValidateRuleForUser("test.rule", map[string]any{"unknown": "value"}, true); err == nil {
		t.Fatal("expected unknown rule config field to be rejected")
	}
	if _, err := service.ValidateRuleForUser("test.rule", map[string]any{}, false); err == nil {
		t.Fatal("expected rule plugin to be unavailable to members by default")
	}

	if err := database.DB.Model(&model.Plugin{}).Where("id = ?", "test.rule").Update("member_usable", true).Error; err != nil {
		t.Fatalf("mark rule plugin member usable: %v", err)
	}
	if _, err := service.ValidateRuleForUser("test.rule", map[string]any{}, false); err != nil {
		t.Fatalf("expected member to use rule plugin: %v", err)
	}
	available, err := service.AvailableFor(false)
	if err != nil {
		t.Fatalf("load available plugins: %v", err)
	}
	if len(available) != 1 || available[0].ID != "test.rule" || len(available[0].RuleFields) != 2 || len(available[0].TargetFields) != 0 {
		t.Fatalf("unexpected available rule plugin: %+v", available)
	}
	if len(available[0].Extensions) != 1 || available[0].Extensions[0] != "rule.evaluate" {
		t.Fatalf("unexpected extensions: %#v", available[0].Extensions)
	}
}

func TestPluginDeleteChecksRuleReferences(t *testing.T) {
	service, database, _ := newTestPluginService(t)
	packageData := buildTestPackage(t, ruleTestManifest(), []byte("\x00asm\x01\x00\x00\x00"))
	if _, err := service.Install(strings.NewReader(string(packageData))); err != nil {
		t.Fatalf("install rule plugin: %v", err)
	}
	link := model.Link{
		Code:           "rule-ref",
		DestinationURL: "https://example.com/",
		OwnerID:        0,
		Active:         true,
		RulesJSON:      `[{"type":"plugin","plugin_id":"test.rule","priority":10}]`,
	}
	if err := database.DB.Create(&link).Error; err != nil {
		t.Fatalf("create link: %v", err)
	}
	if err := service.Delete("test.rule"); err == nil || !strings.Contains(err.Error(), "links or rules") {
		t.Fatalf("expected referenced rule plugin to be protected from deletion, got %v", err)
	}
	if err := database.DB.Model(&link).Update("rules_json", "[]").Error; err != nil {
		t.Fatalf("clear link rules: %v", err)
	}
	if err := service.Delete("test.rule"); err != nil {
		t.Fatalf("delete unreferenced rule plugin: %v", err)
	}
}

func TestUpdateConfigSupportsListFieldsAndNestedSecrets(t *testing.T) {
	service, database, _ := newTestPluginService(t)
	packageData := buildTestPackage(t, listTestManifest(), []byte("\x00asm\x01\x00\x00\x00"))
	if _, err := service.Install(strings.NewReader(string(packageData))); err != nil {
		t.Fatalf("install plugin: %v", err)
	}
	primarySecret := "secret-a"
	backupSecret := "secret-b"
	updated, err := service.UpdateConfig("test.list", map[string]any{
		"instances": []any{
			map[string]any{"id": "primary", "base_url": "https://a.example.com", "password": primarySecret},
			map[string]any{"id": "backup", "base_url": "https://b.example.com", "password": backupSecret},
		},
		"domains": []any{
			map[string]any{"domain": "go.example.com"},
			map[string]any{"domain": "go2.example.com:8443"},
		},
	}, nil, nil)
	if err != nil {
		t.Fatalf("update plugin config: %v", err)
	}
	primaryPath := "instances.primary.password"
	backupPath := "instances.backup.password"
	if !updated.SecretConfigured[primaryPath] || !updated.SecretConfigured[backupPath] {
		t.Fatalf("expected nested secrets to be configured: %#v", updated.SecretConfigured)
	}
	encodedConfig, _ := json.Marshal(updated.Config)
	if strings.Contains(string(encodedConfig), primarySecret) || strings.Contains(string(encodedConfig), backupSecret) {
		t.Fatalf("nested secrets leaked into config view: %s", encodedConfig)
	}
	loaded, err := service.loadSecrets("test.list")
	if err != nil || loaded[primaryPath] != primarySecret || loaded[backupPath] != backupSecret {
		t.Fatalf("unexpected nested secrets: %#v, %v", loaded, err)
	}
	var stored model.PluginSecret
	if err := database.DB.Where("plugin_id = ?", "test.list").First(&stored).Error; err != nil {
		t.Fatalf("load stored plugin secret: %v", err)
	}
	if strings.Contains(stored.Ciphertext, primarySecret) || strings.Contains(stored.Ciphertext, backupSecret) {
		t.Fatal("nested secrets were stored without encryption")
	}

	if err := database.DB.Model(&model.Plugin{}).Where("id = ?", "test.list").Update("enabled", true).Error; err != nil {
		t.Fatalf("enable plugin row: %v", err)
	}
	allowed, hasRegistry := service.AllowedDomains()
	if !hasRegistry || !allowed["go.example.com"] || !allowed["go2.example.com:8443"] {
		t.Fatalf("unexpected allowed domains: %#v", allowed)
	}
	if err := service.ValidateDomainAllowed("unknown.example.com"); err == nil {
		t.Fatal("expected unregistered domain to be rejected")
	}

	if _, err := service.UpdateConfig("test.list", map[string]any{
		"instances": []any{
			map[string]any{"id": "primary.us", "base_url": "https://a.example.com", "password": primarySecret},
			map[string]any{"id": "primary.us", "base_url": "https://c.example.com", "password": backupSecret},
		},
	}, nil, nil); err == nil {
		t.Fatal("expected duplicate list item keys to be rejected")
	}

	updated, err = service.UpdateConfig("test.list", map[string]any{
		"instances": []any{
			map[string]any{"id": "primary", "base_url": "https://a.example.com"},
		},
	}, nil, nil)
	if err != nil {
		t.Fatalf("update list without secrets: %v", err)
	}
	if !updated.SecretConfigured[primaryPath] || updated.SecretConfigured[backupPath] {
		t.Fatalf("expected primary secret preserved and removed item secret cleared: %#v", updated.SecretConfigured)
	}
	loaded, _ = service.loadSecrets("test.list")
	if loaded[primaryPath] != primarySecret {
		t.Fatal("blank nested secret should preserve the existing secret")
	}
	if _, exists := loaded[backupPath]; exists {
		t.Fatalf("removed list item secret should be deleted: %#v", loaded)
	}
	if _, err := service.UpdateConfig("test.list", map[string]any{}, nil, []string{primaryPath}); err == nil {
		t.Fatal("expected clearing a required nested secret to be rejected")
	}
}
