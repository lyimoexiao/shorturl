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
	RuleFields               []Field         `json:"rule_fields"`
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
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Description  string   `json:"description,omitempty"`
	Extensions   []string `json:"extensions"`
	TargetFields []Field  `json:"target_fields"`
	RuleFields   []Field  `json:"rule_fields"`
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

type PageRenderResult struct {
	Handled  bool   `json:"handled"`
	HTML     string `json:"html,omitempty"`
	PluginID string `json:"plugin_id,omitempty"`
}

type GuardResult struct {
	Action   string `json:"action"`
	HTML     string `json:"html,omitempty"`
	PluginID string `json:"plugin_id,omitempty"`
	Message  string `json:"message,omitempty"`
}

type RuleResult struct {
	Action   string `json:"action"`
	Matched  bool   `json:"matched,omitempty"`
	HTML     string `json:"html,omitempty"`
	PluginID string `json:"plugin_id,omitempty"`
	Message  string `json:"message,omitempty"`
}

type ChallengeResult struct {
	ClearanceTTLSeconds int
	ConfigRevision      uint
}

type BrowseInput struct {
	Source   string `json:"source,omitempty"`
	Path     string `json:"path,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}

type BrowseSource struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type BrowseEntry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	IsDir      bool   `json:"is_dir"`
	Selectable bool   `json:"selectable"`
	Size       int64  `json:"size,omitempty"`
	Modified   string `json:"modified,omitempty"`
}

type BrowseResult struct {
	Sources  []BrowseSource `json:"sources"`
	Source   string         `json:"source"`
	Path     string         `json:"path"`
	Parent   string         `json:"parent,omitempty"`
	Entries  []BrowseEntry  `json:"entries"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

type AdminPageView struct {
	PluginID    string `json:"plugin_id"`
	PluginName  string `json:"plugin_name"`
	Key         string `json:"key"`
	Title       string `json:"title"`
	Route       string `json:"route"`
	Menu        bool   `json:"menu"`
	Description string `json:"description,omitempty"`
	FrameURL    string `json:"frame_url"`
}

type HTTPHandleInput struct {
	Method      string         `json:"method"`
	Path        string         `json:"path"`
	Query       string         `json:"query,omitempty"`
	Body        string         `json:"body,omitempty"`
	ContentType string         `json:"content_type,omitempty"`
	Context     map[string]any `json:"context,omitempty"`
}

type HTTPHandleResult struct {
	Status       int
	ContentType  string
	Body         string
	CacheControl string
}

type CreateLinkInput struct {
	Code            string     `json:"code,omitempty"`
	CodeLength      int        `json:"code_length,omitempty"`
	DestinationURL  string     `json:"destination_url"`
	Domain          string     `json:"domain,omitempty"`
	Active          *bool      `json:"active,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	CacheTTLSeconds *int       `json:"cache_ttl_seconds,omitempty"`
}

type CreateLinkResult struct {
	OK        bool   `json:"ok"`
	ID        uint   `json:"id,omitempty"`
	Code      string `json:"code,omitempty"`
	Domain    string `json:"domain,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	Message   string `json:"message,omitempty"`
}
