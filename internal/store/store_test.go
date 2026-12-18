package store

import (
	"path/filepath"
	"testing"
	"time"

	"shorturl/internal/settings"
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
