package plugin

import "testing"

func TestValidateResolvedURL(t *testing.T) {
	valid := []string{
		"https://cdn.example.com/file.zip?sign=abc",
		"http://cdn.example.com:8080/download",
	}
	for _, raw := range valid {
		if _, err := ValidateResolvedURL(raw); err != nil {
			t.Fatalf("ValidateResolvedURL(%q) returned error: %v", raw, err)
		}
	}
	invalid := []string{
		"",
		"ftp://example.com/file.zip",
		"javascript:alert(1)",
		"https://user:pass@example.com/file.zip",
		"https://example.com/file name.zip",
		"/relative/path.zip",
	}
	for _, raw := range invalid {
		if _, err := ValidateResolvedURL(raw); err == nil {
			t.Fatalf("ValidateResolvedURL(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestSanitizeURLForLog(t *testing.T) {
	got := SanitizeURLForLog("https://user:pass@cdn.example.com/file.zip?sign=abc&token=xyz#fragment")
	want := "https://cdn.example.com/file.zip?sign=***&token=***"
	if got != want {
		t.Fatalf("SanitizeURLForLog() = %q, want %q", got, want)
	}
	if got := SanitizeURLForLog("not a url"); got != "" {
		t.Fatalf("expected invalid URL to sanitize to empty, got %q", got)
	}
}

func TestRedactSecrets(t *testing.T) {
	message := "request failed for secret-value and another-secret"
	got := redactSecrets(message, map[string]string{"a": "secret-value", "b": "another-secret"})
	if got != "request failed for [REDACTED] and [REDACTED]" {
		t.Fatalf("unexpected redaction result: %q", got)
	}
}
