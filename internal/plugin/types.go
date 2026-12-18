package plugin

import "time"

const (
	ErrorNotFound      = "not_found"
	ErrorConflict      = "conflict"
	ErrorInvalid       = "invalid"
	ErrorDisabled      = "disabled"
	ErrorNotConfigured = "not_configured"
	ErrorUnavailable   = "unavailable"
	ErrorForbidden     = "forbidden"
)

type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string {
	return e.Message
}

func newError(code, message string) error {
	return &Error{Code: code, Message: message}
}

type PluginView struct {
	ID                       string          `json:"id"`
	Name                     string          `json:"name"`
	Version                  string          `json:"version"`
	APIVersion               string          `json:"api_version"`
	Description              string          `json:"description,omitempty"`
	Runtime                  string          `json:"runtime"`
	Extensions               []string        `json:"extensions"`
	Permissions              []string        `json:"permissions"`
	AllowedHostFields        []string        `json:"allowed_host_fields,omitempty"`
	AllowPrivateNetworkField string          `json:"allow_private_network_field,omitempty"`
	ConfigFields             []Field         `json:"config_fields"`
	TargetFields             []Field         `json:"target_fields"`
	SecretFields             []string        `json:"secret_fields"`
	SecretConfigured         map[string]bool `json:"secret_configured"`
	Limits                   Limits          `json:"limits"`
	Config                   map[string]any  `json:"config"`
	MemberUsable             bool            `json:"member_usable"`
	Enabled                  bool            `json:"enabled"`
	Status                   string          `json:"status"`
	LastError                string          `json:"last_error,omitempty"`
	TestedAt                 *time.Time      `json:"tested_at,omitempty"`
	InstalledAt              time.Time       `json:"installed_at"`
	UpdatedAt                time.Time       `json:"updated_at"`
	ConfigRevision           uint            `json:"config_revision"`
}

type AvailablePluginView struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Version      string  `json:"version"`
	Description  string  `json:"description,omitempty"`
	TargetFields []Field `json:"target_fields"`
}

type TestStep struct {
	Name       string `json:"name"`
	OK         bool   `json:"ok"`
	Message    string `json:"message,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

type TestResult struct {
	OK       bool       `json:"ok"`
	Steps    []TestStep `json:"steps"`
	TestedAt *time.Time `json:"tested_at,omitempty"`
}

type Resolution struct {
	TargetURL       string         `json:"target_url"`
	CacheTTLSeconds int            `json:"cache_ttl_seconds"`
	Metadata        map[string]any `json:"metadata,omitempty"`
}
