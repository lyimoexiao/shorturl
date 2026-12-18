package cache

import (
	"testing"
	"time"
)

func TestSetTTLAndDeletePrefix(t *testing.T) {
	store := New(time.Minute)
	store.SetTTL("link:demo", "value", 10*time.Millisecond)
	store.SetTTL("target:resolve:plugin-1:abc", "resolved", time.Minute)
	store.Set("link:other", "other")
	if value, ok := store.Get("link:demo"); !ok || value != "value" {
		t.Fatalf("expected short-lived entry to be readable, got %#v, %v", value, ok)
	}
	time.Sleep(25 * time.Millisecond)
	if _, ok := store.Get("link:demo"); ok {
		t.Fatal("expected short-lived entry to expire")
	}
	if removed := store.DeletePrefix("target:resolve:plugin-1:"); removed != 1 {
		t.Fatalf("expected one prefixed entry to be removed, got %d", removed)
	}
	if _, ok := store.Get("link:other"); !ok {
		t.Fatal("expected unrelated entry to remain")
	}
}

func TestDefaultTTLAndLRUEviction(t *testing.T) {
	store := New(time.Minute)
	store.SetMaxEntries(2)
	store.Set("a", "alpha")
	store.Set("b", "beta")
	if _, ok := store.Get("a"); !ok {
		t.Fatal("expected a to exist")
	}
	store.Set("c", "gamma")
	if _, ok := store.Get("b"); ok {
		t.Fatal("expected least recently used entry b to be evicted")
	}
	if _, ok := store.Get("a"); !ok {
		t.Fatal("expected recently accessed entry a to remain")
	}
	status := store.Status()
	if status.MaxEntries != 2 || status.Entries != 2 || status.Evictions != 1 {
		t.Fatalf("unexpected cache status after eviction: %+v", status)
	}

	store.SetDefaultTTL(10 * time.Millisecond)
	store.Set("short", "value")
	time.Sleep(25 * time.Millisecond)
	if _, ok := store.Get("short"); ok {
		t.Fatal("expected entry written after SetDefaultTTL to expire")
	}
	if store.Status().TTLSeconds != 0 {
		t.Fatalf("expected default TTL in status to be under one second, got %d", store.Status().TTLSeconds)
	}
}
