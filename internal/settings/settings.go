package settings

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

const (
	ServerURL                   = "server_url"
	CacheTTLSeconds             = "cache_ttl_seconds"
	CacheMaxEntries             = "cache_max_entries"
	CleanupIntervalHours        = "cleanup_interval_hours"
	DefaultProbeIntervalSeconds = "default_probe_interval_seconds"
	ProbeTimeoutMS              = "probe_timeout_ms"
	DefaultProbeStatusCodes     = "default_probe_status_codes"
	DefaultCodeLength           = "default_code_length"
	PasswordMinLength           = "password_min_length"
	AccessLogEnabled            = "access_log_enabled"
	AccessLogSampleRate         = "access_log_sample_rate"
	ClientIPSource              = "client_ip_source"
	ClientIPHeader              = "client_ip_header"
	SessionSlidingTTL           = "session_sliding_ttl"
	StatsTopLinksLimit          = "stats_top_links_limit"
	SessionTTLHours             = "session_ttl_hours"
	AccessRetentionDays         = "access_retention_days"
	AuditRetentionDays          = "audit_retention_days"
)

const (
	MaxCacheTTLSeconds  = 86400
	MaxProbeStatusCodes = 30
)

const (
	ClientIPAuto          = "auto"
	ClientIPRemote        = "remote"
	ClientIPCloudflare    = "cf_connecting_ip"
	ClientIPXRealIP       = "x_real_ip"
	ClientIPXForwardedFor = "x_forwarded_for"
	ClientIPCustom        = "custom"
)

type ValueKind int

const (
	KindURL ValueKind = iota
	KindInt
	KindBool
	KindCodes
	KindEnum
	KindHeader
)

type Definition struct {
	Key     string
	Kind    ValueKind
	Default string
	Min     int
	Max     int
	Options []string
}

var definitions = []Definition{
	{Key: ServerURL, Kind: KindURL, Default: ""},
	{Key: CacheTTLSeconds, Kind: KindInt, Default: "300", Min: 30, Max: MaxCacheTTLSeconds},
	{Key: CacheMaxEntries, Kind: KindInt, Default: "10000", Min: 0, Max: 1000000},
	{Key: CleanupIntervalHours, Kind: KindInt, Default: "6", Min: 1, Max: 168},
	{Key: DefaultProbeIntervalSeconds, Kind: KindInt, Default: "30", Min: 1, Max: 3600},
	{Key: ProbeTimeoutMS, Kind: KindInt, Default: "2000", Min: 500, Max: 10000},
	{Key: DefaultProbeStatusCodes, Kind: KindCodes, Default: ""},
	{Key: DefaultCodeLength, Kind: KindInt, Default: "7", Min: 4, Max: 16},
	{Key: PasswordMinLength, Kind: KindInt, Default: "8", Min: 8, Max: 64},
	{Key: AccessLogEnabled, Kind: KindBool, Default: "true"},
	{Key: AccessLogSampleRate, Kind: KindInt, Default: "100", Min: 1, Max: 100},
	{
		Key:     ClientIPSource,
		Kind:    KindEnum,
		Default: ClientIPAuto,
		Options: []string{ClientIPAuto, ClientIPRemote, ClientIPCloudflare, ClientIPXRealIP, ClientIPXForwardedFor, ClientIPCustom},
	},
	{Key: ClientIPHeader, Kind: KindHeader, Default: ""},
	{Key: SessionSlidingTTL, Kind: KindBool, Default: "false"},
	{Key: StatsTopLinksLimit, Kind: KindInt, Default: "10", Min: 5, Max: 50},
	{Key: SessionTTLHours, Kind: KindInt, Default: "24", Min: 1, Max: 720},
	{Key: AccessRetentionDays, Kind: KindInt, Default: "90", Min: 1, Max: 3650},
	{Key: AuditRetentionDays, Kind: KindInt, Default: "365", Min: 1, Max: 3650},
}

var definitionsByKey = func() map[string]Definition {
	result := make(map[string]Definition, len(definitions))
	for _, definition := range definitions {
		result[definition.Key] = definition
	}
	return result
}()

type Values struct {
	ServerURL                   string
	CacheTTLSeconds             int
	CacheMaxEntries             int
	CleanupIntervalHours        int
	DefaultProbeIntervalSeconds int
	ProbeTimeoutMS              int
	DefaultProbeStatusCodes     []int
	DefaultCodeLength           int
	PasswordMinLength           int
	AccessLogEnabled            bool
	AccessLogSampleRate         int
	ClientIPSource              string
	ClientIPHeader              string
	SessionSlidingTTL           bool
	StatsTopLinksLimit          int
	SessionTTLHours             int
	AccessRetentionDays         int
	AuditRetentionDays          int
}

func Definitions() []Definition {
	result := make([]Definition, len(definitions))
	copy(result, definitions)
	for index := range result {
		if len(result[index].Options) > 0 {
			result[index].Options = append([]string(nil), result[index].Options...)
		}
	}
	return result
}

func Defaults() map[string]string {
	result := make(map[string]string, len(definitions))
	for _, definition := range definitions {
		result[definition.Key] = definition.Default
	}
	return result
}

func Default(key string) string {
	definition, ok := definitionsByKey[key]
	if !ok {
		return ""
	}
	return definition.Default
}

func IsKnown(key string) bool {
	_, ok := definitionsByKey[key]
	return ok
}

func Normalize(key, raw string) (string, error) {
	definition, ok := definitionsByKey[key]
	if !ok {
		return "", fmt.Errorf("unknown setting %s", key)
	}
	value := strings.TrimSpace(raw)
	switch definition.Kind {
	case KindURL:
		return normalizeURL(value)
	case KindInt:
		number, err := strconv.Atoi(value)
		if err != nil {
			return "", fmt.Errorf("%s must be an integer", key)
		}
		if number < definition.Min || number > definition.Max {
			return "", fmt.Errorf("%s must be between %d and %d", key, definition.Min, definition.Max)
		}
		return strconv.Itoa(number), nil
	case KindBool:
		lowered := strings.ToLower(value)
		if lowered != "true" && lowered != "false" {
			return "", fmt.Errorf("%s must be true or false", key)
		}
		return lowered, nil
	case KindCodes:
		return normalizeStatusCodes(value)
	case KindEnum:
		for _, option := range definition.Options {
			if value == option {
				return value, nil
			}
		}
		return "", fmt.Errorf("%s must be one of %s", key, strings.Join(definition.Options, ", "))
	case KindHeader:
		return normalizeHeaderName(value)
	default:
		return "", fmt.Errorf("unsupported setting type for %s", key)
	}
}

func Parse(raw map[string]string) Values {
	valueOf := func(key string) string {
		value, ok := raw[key]
		if !ok {
			return Default(key)
		}
		normalized, err := Normalize(key, value)
		if err != nil {
			return Default(key)
		}
		return normalized
	}
	intOf := func(key string) int {
		number, _ := strconv.Atoi(valueOf(key))
		return number
	}
	boolOf := func(key string) bool {
		return valueOf(key) == "true"
	}

	return Values{
		ServerURL:                   valueOf(ServerURL),
		CacheTTLSeconds:             intOf(CacheTTLSeconds),
		CacheMaxEntries:             intOf(CacheMaxEntries),
		CleanupIntervalHours:        intOf(CleanupIntervalHours),
		DefaultProbeIntervalSeconds: intOf(DefaultProbeIntervalSeconds),
		ProbeTimeoutMS:              intOf(ProbeTimeoutMS),
		DefaultProbeStatusCodes:     ParseCodes(valueOf(DefaultProbeStatusCodes)),
		DefaultCodeLength:           intOf(DefaultCodeLength),
		PasswordMinLength:           intOf(PasswordMinLength),
		AccessLogEnabled:            boolOf(AccessLogEnabled),
		AccessLogSampleRate:         intOf(AccessLogSampleRate),
		ClientIPSource:              valueOf(ClientIPSource),
		ClientIPHeader:              valueOf(ClientIPHeader),
		SessionSlidingTTL:           boolOf(SessionSlidingTTL),
		StatsTopLinksLimit:          intOf(StatsTopLinksLimit),
		SessionTTLHours:             intOf(SessionTTLHours),
		AccessRetentionDays:         intOf(AccessRetentionDays),
		AuditRetentionDays:          intOf(AuditRetentionDays),
	}
}

func ParseCodes(value string) []int {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	codes := make([]int, 0, len(parts))
	for _, part := range parts {
		number, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || number < 100 || number > 599 {
			continue
		}
		codes = append(codes, number)
	}
	if len(codes) == 0 {
		return nil
	}
	sort.Ints(codes)
	return codes
}

func normalizeURL(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if len(value) > 512 || strings.ContainsAny(value, " \t\r\n") {
		return "", fmt.Errorf("server_url must be a valid http or https URL")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("server_url must be a valid http or https URL without query or fragment")
	}
	normalized := strings.TrimRight(parsed.String(), "/")
	if len(normalized) > 512 {
		return "", fmt.Errorf("server_url must not exceed 512 characters")
	}
	return normalized, nil
}

func normalizeHeaderName(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if len(value) > 64 {
		return "", fmt.Errorf("client_ip_header must not exceed 64 characters")
	}
	for index := 0; index < len(value); index++ {
		if !isHeaderNameChar(value[index]) {
			return "", fmt.Errorf("client_ip_header must be a valid HTTP header name")
		}
	}
	return value, nil
}

func isHeaderNameChar(char byte) bool {
	if (char >= '0' && char <= '9') || (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') {
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", char) >= 0
}

func normalizeStatusCodes(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	parts := strings.Split(value, ",")
	if len(parts) > MaxProbeStatusCodes {
		return "", fmt.Errorf("default_probe_status_codes must contain at most %d values", MaxProbeStatusCodes)
	}
	seen := make(map[int]struct{}, len(parts))
	codes := make([]int, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			return "", fmt.Errorf("default_probe_status_codes must be comma-separated status codes")
		}
		code, err := strconv.Atoi(item)
		if err != nil || code < 100 || code > 599 {
			return "", fmt.Errorf("default_probe_status_codes must only contain status codes between 100 and 599")
		}
		if _, exists := seen[code]; exists {
			continue
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
	}
	sort.Ints(codes)
	values := make([]string, len(codes))
	for index, code := range codes {
		values[index] = strconv.Itoa(code)
	}
	return strings.Join(values, ","), nil
}
