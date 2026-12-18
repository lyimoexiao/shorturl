package settings

import (
	"strings"
	"testing"
)

func TestDefaultsCoverDefinitions(t *testing.T) {
	defaults := Defaults()
	if len(defaults) != len(Definitions()) {
		t.Fatalf("defaults count %d does not match definitions %d", len(defaults), len(Definitions()))
	}
	for _, definition := range Definitions() {
		value, ok := defaults[definition.Key]
		if !ok || value != definition.Default {
			t.Fatalf("missing or unexpected default for %s: %q, %v", definition.Key, value, ok)
		}
	}
}

func TestNormalize(t *testing.T) {
	valid := []struct {
		key  string
		raw  string
		want string
	}{
		{key: ServerURL, raw: " https://short.example.com/base/ ", want: "https://short.example.com/base"},
		{key: ServerURL, raw: "", want: ""},
		{key: CacheTTLSeconds, raw: "0300", want: "300"},
		{key: CacheMaxEntries, raw: "0", want: "0"},
		{key: AccessLogEnabled, raw: "TRUE", want: "true"},
		{key: DefaultProbeStatusCodes, raw: "302,200,302,404", want: "200,302,404"},
		{key: DefaultProbeStatusCodes, raw: "", want: ""},
		{key: ClientIPSource, raw: ClientIPXForwardedFor, want: ClientIPXForwardedFor},
		{key: ClientIPSource, raw: ClientIPCustom, want: ClientIPCustom},
		{key: ClientIPHeader, raw: " X-Client-IP ", want: "X-Client-IP"},
		{key: ClientIPHeader, raw: "", want: ""},
	}
	for _, testCase := range valid {
		got, err := Normalize(testCase.key, testCase.raw)
		if err != nil || got != testCase.want {
			t.Fatalf("Normalize(%s, %q) = %q, %v; want %q", testCase.key, testCase.raw, got, err, testCase.want)
		}
	}

	invalid := []struct {
		key string
		raw string
	}{
		{key: ServerURL, raw: "ftp://short.example.com"},
		{key: ServerURL, raw: "https://short.example.com?a=1"},
		{key: ServerURL, raw: "https://user:secret@short.example.com"},
		{key: CacheTTLSeconds, raw: "29"},
		{key: CacheMaxEntries, raw: "-1"},
		{key: CleanupIntervalHours, raw: "169"},
		{key: DefaultProbeIntervalSeconds, raw: "0"},
		{key: ProbeTimeoutMS, raw: "499"},
		{key: DefaultProbeStatusCodes, raw: "200,700"},
		{key: DefaultProbeStatusCodes, raw: "200,,204"},
		{key: DefaultCodeLength, raw: "3"},
		{key: PasswordMinLength, raw: "7"},
		{key: AccessLogEnabled, raw: "yes"},
		{key: AccessLogSampleRate, raw: "101"},
		{key: ClientIPSource, raw: "unknown"},
		{key: ClientIPHeader, raw: "Bad Header"},
		{key: ClientIPHeader, raw: "X-Client-IP\r\nX-Injected: 1"},
		{key: ClientIPHeader, raw: strings.Repeat("a", 65)},
		{key: SessionSlidingTTL, raw: "1"},
		{key: StatsTopLinksLimit, raw: "4"},
		{key: SessionTTLHours, raw: "721"},
		{key: AccessRetentionDays, raw: "0"},
		{key: AuditRetentionDays, raw: "3651"},
		{key: "unknown_key", raw: "1"},
	}
	for _, testCase := range invalid {
		if got, err := Normalize(testCase.key, testCase.raw); err == nil {
			t.Fatalf("Normalize(%s, %q) unexpectedly succeeded with %q", testCase.key, testCase.raw, got)
		}
	}
}

func TestParseFallsBackToDefaults(t *testing.T) {
	values := Parse(map[string]string{
		CacheTTLSeconds:         "invalid",
		DefaultProbeStatusCodes: "301,200",
		AccessLogEnabled:        "false",
		ClientIPSource:          ClientIPRemote,
		ClientIPHeader:          "X-Client-IP",
	})
	if values.CacheTTLSeconds != 300 {
		t.Fatalf("expected invalid cache TTL to fall back to 300, got %d", values.CacheTTLSeconds)
	}
	if len(values.DefaultProbeStatusCodes) != 2 || values.DefaultProbeStatusCodes[0] != 200 || values.DefaultProbeStatusCodes[1] != 301 {
		t.Fatalf("unexpected probe codes: %v", values.DefaultProbeStatusCodes)
	}
	if values.AccessLogEnabled {
		t.Fatal("expected access log disabled")
	}
	if values.ClientIPSource != ClientIPRemote {
		t.Fatalf("unexpected client IP source: %q", values.ClientIPSource)
	}
	if values.ClientIPHeader != "X-Client-IP" {
		t.Fatalf("unexpected client IP header: %q", values.ClientIPHeader)
	}
}
