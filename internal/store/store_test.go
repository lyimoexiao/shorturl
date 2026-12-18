package store

import (
	"path/filepath"
	"testing"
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
