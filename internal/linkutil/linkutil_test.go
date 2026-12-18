package linkutil

import "testing"

func TestNormalizeDomain(t *testing.T) {
	testCases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: "Example.COM.", want: "example.com", ok: true},
		{raw: "go.example.com:8443", want: "go.example.com:8443", ok: true},
		{raw: "go.example.com:443", want: "go.example.com", ok: true},
		{raw: "go.example.com:80", want: "go.example.com", ok: true},
		{raw: "localhost:8080", want: "localhost:8080", ok: true},
		{raw: "", ok: false},
		{raw: "https://example.com", ok: false},
		{raw: "example.com/path", ok: false},
		{raw: "example.com:abc", ok: false},
		{raw: "example.com:70000", ok: false},
		{raw: "-bad.example.com", ok: false},
	}
	for _, testCase := range testCases {
		got, ok := NormalizeDomain(testCase.raw)
		if got != testCase.want || ok != testCase.ok {
			t.Fatalf("NormalizeDomain(%q) = (%q, %v), want (%q, %v)", testCase.raw, got, ok, testCase.want, testCase.ok)
		}
	}
}

func TestNormalizeRequestHost(t *testing.T) {
	testCases := []struct {
		raw    string
		scheme string
		want   string
	}{
		{raw: "Example.COM", scheme: "https", want: "example.com"},
		{raw: "Example.COM:443", scheme: "https", want: "example.com"},
		{raw: "Example.COM:8080", scheme: "https", want: "example.com:8080"},
		{raw: "Example.COM:80", scheme: "http", want: "example.com"},
		{raw: "Example.COM:8443", scheme: "http", want: "example.com:8443"},
		{raw: "localhost:8080", scheme: "http", want: "localhost:8080"},
		{raw: "[::1]:8080", scheme: "http", want: "[::1]:8080"},
	}
	for _, testCase := range testCases {
		if got := NormalizeRequestHost(testCase.raw, testCase.scheme); got != testCase.want {
			t.Fatalf("NormalizeRequestHost(%q, %q) = %q, want %q", testCase.raw, testCase.scheme, got, testCase.want)
		}
	}
}

func TestCacheAndSelectionKeys(t *testing.T) {
	if got := CacheKey("", "demo"); got != "link:demo" {
		t.Fatalf("unexpected generic cache key: %q", got)
	}
	if got := CacheKey("go.example.com", "demo"); got != "link:go.example.com:demo" {
		t.Fatalf("unexpected domain cache key: %q", got)
	}
	if got := SelectionKey("go.example.com", "demo"); got != "go.example.com|demo" {
		t.Fatalf("unexpected selection key: %q", got)
	}
}
