package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shorturl/internal/cache"
	"shorturl/internal/model"
	"shorturl/internal/store"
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
