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
