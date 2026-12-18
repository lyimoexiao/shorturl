package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/settings"
)

func TestMigrateCreatesAccessLogPaginationIndex(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "shorturl.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatalf("get sql database: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})
	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate store: %v", err)
	}

	var columns []string
	if err := database.DB.Raw("SELECT name FROM pragma_index_info('idx_access_logs_link_id_id') ORDER BY seqno").Scan(&columns).Error; err != nil {
		t.Fatalf("inspect access log index: %v", err)
	}
	if len(columns) != 2 || columns[0] != "link_id" || columns[1] != "id" {
		t.Fatalf("unexpected access log pagination index columns: %v", columns)
	}
}

func TestMigrateSeedsSettingsAndCleanupInterval(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "shorturl.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatalf("get sql database: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})
	if err := database.MigrateWithDefaults(map[string]string{
		settings.SessionTTLHours: "48",
	}); err != nil {
		t.Fatalf("migrate store: %v", err)
	}
	all, err := database.AllSettings()
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	if all[settings.SessionTTLHours] != "48" {
		t.Fatalf("expected env default to seed session TTL, got %q", all[settings.SessionTTLHours])
	}
	if all[settings.CacheTTLSeconds] != "300" || all[settings.AccessLogEnabled] != "true" {
		t.Fatalf("expected default settings to be seeded: %+v", all)
	}
	if database.cleanupInterval() != 6*time.Hour {
		t.Fatalf("unexpected default cleanup interval: %s", database.cleanupInterval())
	}
	if err := database.SetSettings(map[string]string{settings.CleanupIntervalHours: "12"}); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	if database.cleanupInterval() != 12*time.Hour {
		t.Fatalf("unexpected updated cleanup interval: %s", database.cleanupInterval())
	}
	database.NotifyCleanupScheduleChanged()
}

type legacyLink struct {
	ID                   uint   `gorm:"primaryKey"`
	Code                 string `gorm:"uniqueIndex;size:64;not null"`
	DestinationURL       string `gorm:"not null"`
	RoutingMode          string `gorm:"size:32;not null;default:single"`
	TargetsJSON          string `gorm:"type:text"`
	ProbeEnabled         bool   `gorm:"not null;default:false"`
	ProbeIntervalSeconds int    `gorm:"not null;default:30"`
	ProbeStatusCodesJSON string `gorm:"type:text"`
	CacheTTLSeconds      int    `gorm:"not null;default:0"`
	OwnerID              uint   `gorm:"index;not null"`
	Active               bool   `gorm:"not null;default:true"`
	CreatedAt            time.Time
	ExpiresAt            *time.Time
	RulesJSON            string `gorm:"type:text;not null"`
}

func (legacyLink) TableName() string {
	return "links"
}

func TestMigrateReplacesUniqueCodeIndexWithDomainCompositeIndex(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "shorturl.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatalf("get sql database: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})
	if err := database.DB.AutoMigrate(&legacyLink{}); err != nil {
		t.Fatalf("migrate legacy link table: %v", err)
	}
	legacy := legacyLink{
		Code:           "dup",
		DestinationURL: "https://example.com/legacy",
		OwnerID:        1,
		Active:         true,
		RulesJSON:      "[]",
	}
	if err := database.DB.Create(&legacy).Error; err != nil {
		t.Fatalf("create legacy link: %v", err)
	}

	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate store: %v", err)
	}

	var codeIndexSQL string
	if err := database.DB.Raw("SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_links_code'").Scan(&codeIndexSQL).Error; err != nil {
		t.Fatalf("inspect code index: %v", err)
	}
	if strings.Contains(strings.ToUpper(codeIndexSQL), "UNIQUE") {
		t.Fatalf("expected code index to be non-unique, got %q", codeIndexSQL)
	}
	var domainIndexSQL string
	if err := database.DB.Raw("SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_links_domain_code'").Scan(&domainIndexSQL).Error; err != nil {
		t.Fatalf("inspect domain index: %v", err)
	}
	if !strings.Contains(strings.ToUpper(domainIndexSQL), "UNIQUE") {
		t.Fatalf("expected domain+code index to be unique, got %q", domainIndexSQL)
	}

	first := model.Link{Code: "dup", Domain: "a.example.com", DestinationURL: "https://example.com/a", OwnerID: 1, Active: true, RulesJSON: "[]"}
	if err := database.DB.Create(&first).Error; err != nil {
		t.Fatalf("create same code on a different domain: %v", err)
	}
	second := model.Link{Code: "dup", Domain: "b.example.com", DestinationURL: "https://example.com/b", OwnerID: 1, Active: true, RulesJSON: "[]"}
	if err := database.DB.Create(&second).Error; err != nil {
		t.Fatalf("create same code on a second domain: %v", err)
	}
	duplicate := model.Link{Code: "dup", Domain: "a.example.com", DestinationURL: "https://example.com/dup", OwnerID: 1, Active: true, RulesJSON: "[]"}
	if err := database.DB.Create(&duplicate).Error; err == nil {
		t.Fatal("expected duplicate domain+code to be rejected")
	}
}
