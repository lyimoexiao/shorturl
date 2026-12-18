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

type Link struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	Code                 string     `gorm:"uniqueIndex;size:64;not null" json:"code"`
	DestinationURL       string     `gorm:"not null" json:"destination_url"`
	RoutingMode          string     `gorm:"size:32;not null;default:single" json:"routing_mode"`
	TargetsJSON          string     `gorm:"type:text" json:"-"`
	ProbeEnabled         bool       `gorm:"not null;default:false" json:"probe_enabled"`
	ProbeIntervalSeconds int        `gorm:"not null;default:30" json:"probe_interval_seconds"`
	ProbeStatusCodesJSON string     `gorm:"type:text" json:"-"`
	OwnerID              uint       `gorm:"index;not null" json:"owner_id"`
	Active               bool       `gorm:"not null;default:true" json:"active"`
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
	ID          uint      `gorm:"primaryKey" json:"id"`
	LinkID      uint      `gorm:"index" json:"link_id"`
	Code        string    `gorm:"size:64;index;not null" json:"code"`
	Status      int       `json:"status"`
	TargetURL   string    `json:"target_url,omitempty"`
	IP          string    `gorm:"size:64" json:"ip,omitempty"`
	CountryCode string    `gorm:"size:8" json:"country_code,omitempty"`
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
	Type        string `json:"type"`
	Mode        string `json:"mode,omitempty"`
	Pattern     string `json:"pattern,omitempty"`
	TargetURL   string `json:"target_url,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	Priority    int    `json:"priority,omitempty"`
}

type RedirectTarget struct {
	URL    string `json:"url"`
	Weight int    `json:"weight,omitempty"`
}
