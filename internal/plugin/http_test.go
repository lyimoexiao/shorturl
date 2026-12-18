package plugin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestDisallowedIP(t *testing.T) {
	cases := []struct {
		address      string
		allowPrivate bool
		disallowed   bool
	}{
		{address: "127.0.0.1", allowPrivate: false, disallowed: true},
		{address: "127.0.0.1", allowPrivate: true, disallowed: false},
		{address: "10.0.0.1", allowPrivate: false, disallowed: true},
		{address: "10.0.0.1", allowPrivate: true, disallowed: false},
		{address: "169.254.169.254", allowPrivate: true, disallowed: true},
		{address: "100.100.100.200", allowPrivate: true, disallowed: true},
		{address: "8.8.8.8", allowPrivate: false, disallowed: false},
		{address: "::ffff:127.0.0.1", allowPrivate: false, disallowed: true},
		{address: "fe80::1", allowPrivate: true, disallowed: true},
	}
	for _, item := range cases {
		got := disallowedIP(netip.MustParseAddr(item.address), item.allowPrivate)
		if got != item.disallowed {
			t.Fatalf("disallowedIP(%s, %v) = %v, want %v", item.address, item.allowPrivate, got, item.disallowed)
		}
	}
}

func TestHTTPCapabilityEnforcesAllowlistAndPrivateNetworkSetting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()

	manifest := normalizedTestManifest(t)
	blocked, err := NewHTTPCapability(manifest, map[string]any{
		"base_url":               server.URL,
		"allow_private_networks": false,
	})
	if err != nil {
		t.Fatalf("create blocked capability: %v", err)
	}
	if _, err := blocked.Do(context.Background(), HTTPRequest{Method: "GET", URL: server.URL}); err == nil {
		t.Fatal("expected loopback request to be rejected by default")
	}

	allowed, err := NewHTTPCapability(manifest, map[string]any{
		"base_url":               server.URL,
		"allow_private_networks": true,
	})
	if err != nil {
		t.Fatalf("create allowed capability: %v", err)
	}
	response, err := allowed.Do(context.Background(), HTTPRequest{Method: "GET", URL: server.URL})
	if err != nil {
		t.Fatalf("allowed request failed: %v", err)
	}
	if response.Status != http.StatusOK || response.Body != "ok" {
		t.Fatalf("unexpected response: %+v", response)
	}
	if _, err := allowed.Do(context.Background(), HTTPRequest{Method: "GET", URL: "http://example.com"}); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("expected disallowed host error, got %v", err)
	}
	if _, err := allowed.Do(context.Background(), HTTPRequest{
		Method:  "GET",
		URL:     server.URL,
		Headers: map[string]string{"Cookie": "session=secret"},
	}); err == nil {
		t.Fatal("expected Cookie header to be rejected")
	}
}
