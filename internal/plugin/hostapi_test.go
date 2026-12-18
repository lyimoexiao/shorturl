package plugin

import (
	"testing"
	"time"
)

func TestFilterHTTPContextOnlyAllowsSafeKeys(t *testing.T) {
	manifest := normalizedTestManifest(t)
	context := map[string]any{
		"plugin_id":        "test.plugin",
		"plugin_base_path": "/__shorturl/plugins/test.plugin",
		"admin":            true,
		"host":             "go.example.com",
		"request_host":     "go.example.com:8080",
		"base_url":         "https://go.example.com",
		"client_ip":        "203.0.113.10",
		"user_id":          uint(1),
		"username":         "alice",
		"role":             "admin",
	}
	filtered := filterHTTPContext(manifest, context)
	if len(filtered) != 6 {
		t.Fatalf("expected only safe HTTP context keys without request.read, got %#v", filtered)
	}
	for _, key := range []string{"plugin_id", "plugin_base_path", "admin", "host", "request_host", "base_url"} {
		if _, ok := filtered[key]; !ok {
			t.Fatalf("missing safe context key %q: %#v", key, filtered)
		}
	}
	for _, key := range []string{"client_ip", "user_id", "username", "role"} {
		if _, ok := filtered[key]; ok {
			t.Fatalf("unexpected context key %q: %#v", key, filtered)
		}
	}

	manifest.Permissions = append(manifest.Permissions, "request.read")
	filtered = filterHTTPContext(manifest, context)
	if filtered["client_ip"] != "203.0.113.10" {
		t.Fatalf("expected request.read to allow client_ip: %#v", filtered)
	}
	for _, key := range []string{"user_id", "username", "role"} {
		if _, ok := filtered[key]; ok {
			t.Fatalf("user identity key %q must never be exposed: %#v", key, filtered)
		}
	}
}

func TestChallengeCookieValidation(t *testing.T) {
	service, _, _ := newTestPluginService(t)
	value, err := service.IssueChallengeCookie("official.challenge", 3, 30*time.Minute)
	if err != nil {
		t.Fatalf("issue challenge cookie: %v", err)
	}
	now := time.Now()
	if !service.ValidateChallengeCookie("official.challenge", 3, value, now) {
		t.Fatal("expected issued challenge cookie to validate")
	}
	if service.ValidateChallengeCookie("official.challenge", 4, value, now) {
		t.Fatal("expected config revision mismatch to reject cookie")
	}
	if service.ValidateChallengeCookie("other.challenge", 3, value, now) {
		t.Fatal("expected plugin mismatch to reject cookie")
	}
	if service.ValidateChallengeCookie("official.challenge", 3, value, now.Add(31*time.Minute)) {
		t.Fatal("expected expired challenge cookie to be rejected")
	}
	tampered := value[:len(value)-1] + "A"
	if tampered == value {
		tampered = value[:len(value)-1] + "B"
	}
	if service.ValidateChallengeCookie("official.challenge", 3, tampered, now) {
		t.Fatal("expected tampered challenge cookie to be rejected")
	}
}
