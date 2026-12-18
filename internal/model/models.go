package model

import "time"

type User struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Username     string    `gorm:"uniqueIndex;size:64;not null" json:"username"`
	PasswordHash string    `gorm:"not null" json:"-"`
	Role         string    `gorm:"size:32;not null;default:member" json:"role"`
	Active       bool      `gorm:"not null;default:true" json:"active"`
	CreatedAt    time.Time `json:"created_at"`
}

type Session struct {
	TokenHash string    `gorm:"primaryKey;size:64" json:"-"`
	UserID    uint      `gorm:"index;not null" json:"user_id"`
	User      User      `gorm:"foreignKey:UserID" json:"-"`
	IP        string    `gorm:"size:64" json:"ip,omitempty"`
	UserAgent string    `gorm:"type:text" json:"user_agent,omitempty"`
	ExpiresAt time.Time `gorm:"index;not null" json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

type PasskeyCredential struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	UserID         uint       `gorm:"index;not null" json:"user_id"`
	Name           string     `gorm:"size:128;not null" json:"name"`
	CredentialID   string     `gorm:"uniqueIndex;size:512;not null" json:"-"`
	CredentialJSON string     `gorm:"type:text;not null" json:"-"`
	SignCount      uint32     `gorm:"not null;default:0" json:"sign_count"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
}

type PasskeyChallenge struct {
	ID              string    `gorm:"primaryKey;size:64" json:"-"`
	UserID          *uint     `gorm:"index" json:"-"`
	Kind            string    `gorm:"size:32;not null" json:"-"`
	SessionDataJSON string    `gorm:"type:text;not null" json:"-"`
	ExpiresAt       time.Time `gorm:"index;not null" json:"-"`
	CreatedAt       time.Time `json:"-"`
}

type Link struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	Code                 string     `gorm:"size:64;not null;index:idx_links_code;uniqueIndex:idx_links_domain_code,priority:2" json:"code"`
	Domain               string     `gorm:"size:253;not null;default:'';index;uniqueIndex:idx_links_domain_code,priority:1" json:"domain"`
	DestinationURL       string     `gorm:"not null" json:"destination_url"`
	RoutingMode          string     `gorm:"size:32;not null;default:single" json:"routing_mode"`
	TargetsJSON          string     `gorm:"type:text" json:"-"`
	ProbeEnabled         bool       `gorm:"not null;default:false" json:"probe_enabled"`
	ProbeIntervalSeconds int        `gorm:"not null;default:30" json:"probe_interval_seconds"`
	ProbeStatusCodesJSON string     `gorm:"type:text" json:"-"`
	CacheTTLSeconds      int        `gorm:"not null;default:0" json:"cache_ttl_seconds"`
	OwnerID              uint       `gorm:"index;not null" json:"owner_id"`
	Active               bool       `gorm:"not null" json:"active"`
	CreatedAt            time.Time  `json:"created_at"`
	ExpiresAt            *time.Time `json:"expires_at,omitempty"`
	RulesJSON            string     `gorm:"type:text;not null" json:"-"`
}

type APIKey struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	UserID     uint       `gorm:"index;not null" json:"user_id"`
	Name       string     `gorm:"size:128;not null" json:"name"`
	KeyHash    string     `gorm:"uniqueIndex;size:64;not null" json:"-"`
	Prefix     string     `gorm:"size:16;not null" json:"prefix"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

type AuditLog struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	UserID       *uint     `gorm:"index" json:"user_id,omitempty"`
	Action       string    `gorm:"size:64;not null" json:"action"`
	ResourceType string    `gorm:"size:64;not null" json:"resource_type"`
	ResourceID   string    `gorm:"size:128" json:"resource_id,omitempty"`
	DetailJSON   string    `gorm:"type:text" json:"detail_json,omitempty"`
	IP           string    `gorm:"size:64" json:"ip,omitempty"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`
}

type AccessLog struct {
	ID          uint      `gorm:"primaryKey;index:idx_access_logs_link_id_id,priority:2" json:"id"`
	LinkID      uint      `gorm:"index:idx_access_logs_link_id_id,priority:1" json:"link_id"`
	Code        string    `gorm:"size:64;index;not null" json:"code"`
	Domain      string    `gorm:"size:253;index" json:"domain,omitempty"`
	Status      int       `json:"status"`
	TargetURL   string    `json:"target_url,omitempty"`
	IP          string    `gorm:"size:64" json:"ip,omitempty"`
	CountryCode string    `gorm:"size:8;index" json:"country_code,omitempty"`
	CountryName string    `gorm:"size:128" json:"country_name,omitempty"`
	Province    string    `gorm:"size:128" json:"province,omitempty"`
	City        string    `gorm:"size:128" json:"city,omitempty"`
	County      string    `gorm:"size:128" json:"county,omitempty"`
	UserAgent   string    `gorm:"type:text" json:"user_agent,omitempty"`
	Referer     string    `gorm:"type:text" json:"referer,omitempty"`
	UserID      *uint     `gorm:"index" json:"user_id,omitempty"`
	CreatedAt   time.Time `gorm:"index" json:"created_at"`
}

type Setting struct {
	Key   string `gorm:"primaryKey;size:128" json:"key"`
	Value string `gorm:"not null" json:"value"`
}

type Rule struct {
	Type        string         `json:"type"`
	Mode        string         `json:"mode,omitempty"`
	Pattern     string         `json:"pattern,omitempty"`
	TargetURL   string         `json:"target_url,omitempty"`
	CountryCode string         `json:"country_code,omitempty"`
	PluginID    string         `json:"plugin_id,omitempty"`
	Config      map[string]any `json:"config,omitempty"`
	Priority    int            `json:"priority,omitempty"`
}

type RedirectTarget struct {
	Type     string         `json:"type,omitempty"`
	URL      string         `json:"url,omitempty"`
	PluginID string         `json:"plugin_id,omitempty"`
	Config   map[string]any `json:"config,omitempty"`
	Weight   int            `json:"weight,omitempty"`
}

type Plugin struct {
	ID             string     `gorm:"primaryKey;size:64" json:"id"`
	Name           string     `gorm:"size:128;not null" json:"name"`
	Version        string     `gorm:"size:64;not null" json:"version"`
	APIVersion     string     `gorm:"size:32;not null" json:"api_version"`
	Description    string     `gorm:"type:text" json:"description,omitempty"`
	ManifestJSON   string     `gorm:"type:text;not null" json:"-"`
	ConfigJSON     string     `gorm:"type:text;not null" json:"-"`
	ConfigRevision uint       `gorm:"not null;default:1" json:"config_revision"`
	Enabled        bool       `gorm:"not null;default:false" json:"enabled"`
	MemberUsable   bool       `gorm:"not null;default:false" json:"member_usable"`
	Status         string     `gorm:"size:32;not null;default:disabled" json:"status"`
	LastError      string     `gorm:"type:text" json:"last_error,omitempty"`
	TestedAt       *time.Time `json:"tested_at,omitempty"`
	InstalledAt    time.Time  `gorm:"autoCreateTime" json:"installed_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

type PluginSecret struct {
	PluginID   string    `gorm:"primaryKey;size:64" json:"-"`
	Ciphertext string    `gorm:"type:text;not null" json:"-"`
	UpdatedAt  time.Time `json:"-"`
}
