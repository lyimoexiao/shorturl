package balancer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
)

func TestWeightedRoundRobin(t *testing.T) {
	resolver := New()
	targets := []model.RedirectTarget{{Type: "url", URL: "https://a.example"}, {Type: "url", URL: "https://b.example", Weight: 1}}
	targets[0].Weight = 2
	want := []string{"https://a.example", "https://a.example", "https://b.example", "https://a.example"}
	for index, expected := range want {
		got := resolver.SelectWithProbe("weighted", targets, "round_robin", false, time.Minute, nil, nil)
		if got.URL != expected {
			t.Fatalf("selection %d = %q, want %q", index, got.URL, expected)
		}
	}
}

func TestFailoverProbesPluginTargetsAndCachesHealth(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer bad.Close()
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer healthy.Close()

	targets := []model.RedirectTarget{
		{Type: "plugin", PluginID: "official.openlist", Config: map[string]any{"path": "/bad"}},
		{Type: "plugin", PluginID: "official.openlist", Config: map[string]any{"path": "/healthy"}},
	}
	var resolveCalls atomic.Int64
	resolve := func(_ context.Context, target model.RedirectTarget) (string, error) {
		resolveCalls.Add(1)
		if target.Config["path"] == "/healthy" {
			return healthy.URL, nil
		}
		return bad.URL, nil
	}
	resolver := New()
	for attempt := 0; attempt < 2; attempt++ {
		got := resolver.SelectWithProbe("failover-code", targets, "failover", true, time.Minute, nil, resolve)
		if got.Config["path"] != "/healthy" {
			t.Fatalf("attempt %d selected %#v", attempt, got)
		}
	}
	if resolveCalls.Load() != 2 {
		t.Fatalf("expected cached health results to avoid re-resolution, got %d calls", resolveCalls.Load())
	}
}

func TestCustomHealthyStatusCodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	targets := []model.RedirectTarget{{Type: "url", URL: server.URL}}
	resolver := New()
	if got := resolver.SelectWithProbe("custom", targets, "failover", true, time.Minute, []int{404}, nil); got.URL != server.URL {
		t.Fatalf("expected 404 to be treated as healthy, got %#v", got)
	}
}

func TestSetTimeoutAffectsProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(80 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	resolver := New()
	resolver.SetTimeout(20 * time.Millisecond)
	if resolver.probe(server.URL, nil) {
		t.Fatal("expected probe to time out with a 20ms timeout")
	}
	resolver.SetTimeout(500 * time.Millisecond)
	if !resolver.probe(server.URL, nil) {
		t.Fatal("expected probe to succeed after increasing timeout")
	}
	if resolver.Timeout() != 500*time.Millisecond {
		t.Fatalf("unexpected resolver timeout: %s", resolver.Timeout())
	}
}
