package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/settings"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Store struct {
	DB          *gorm.DB
	cleanupWake chan struct{}
}

func Open(path string) (*Store, error) {
	database, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := database.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		return nil, fmt.Errorf("enable sqlite wal: %w", err)
	}
	return &Store{DB: database, cleanupWake: make(chan struct{}, 1)}, nil
}

func (s *Store) Migrate() error {
	return s.MigrateWithDefaults(nil)
}

func (s *Store) MigrateWithDefaults(overrides map[string]string) error {
	if err := s.DB.AutoMigrate(&model.User{}, &model.Session{}, &model.PasskeyCredential{}, &model.PasskeyChallenge{}, &model.Link{}, &model.APIKey{}, &model.AuditLog{}, &model.AccessLog{}, &model.Setting{}, &model.Plugin{}, &model.PluginSecret{}); err != nil {
		return err
	}
	if err := s.normalizeLinkIndexes(); err != nil {
		return err
	}
	defaults := settings.Defaults()
	for key, value := range overrides {
		if _, known := defaults[key]; known && value != "" {
			defaults[key] = value
		}
	}
	for key, value := range defaults {
		setting := model.Setting{Key: key, Value: value}
		if err := s.DB.Where("key = ?", setting.Key).FirstOrCreate(&setting).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) normalizeLinkIndexes() error {
	var existingSQL string
	if err := s.DB.Raw("SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_links_code'").Scan(&existingSQL).Error; err != nil {
		return err
	}
	if strings.Contains(strings.ToUpper(existingSQL), "UNIQUE") {
		if err := s.DB.Exec("DROP INDEX IF EXISTS idx_links_code").Error; err != nil {
			return err
		}
	}
	if err := s.DB.Exec("CREATE INDEX IF NOT EXISTS idx_links_code ON links(code)").Error; err != nil {
		return err
	}
	if err := s.DB.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_links_domain_code ON links(domain, code)").Error; err != nil {
		return err
	}
	return nil
}

func (s *Store) AllSettings() (map[string]string, error) {
	var rows []model.Setting
	if err := s.DB.Order("key ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]string, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Value
	}
	return result, nil
}

func (s *Store) SetSettings(values map[string]string) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		for key, value := range values {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "key"}},
				DoUpdates: clause.AssignmentColumns([]string{"value"}),
			}).Create(&model.Setting{Key: key, Value: value}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) EnsureAdmin(username, password string) error {
	var count int64
	if err := s.DB.Model(&model.User{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.DB.Create(&model.User{Username: username, PasswordHash: string(hash), Role: "admin", Active: true}).Error
}

func (s *Store) Cleanup(ctx context.Context) error {
	accessRetention := s.SettingInt(settings.AccessRetentionDays, 90)
	auditRetention := s.SettingInt(settings.AuditRetentionDays, 365)
	accessBefore := time.Now().AddDate(0, 0, -accessRetention)
	auditBefore := time.Now().AddDate(0, 0, -auditRetention)
	if err := s.DB.WithContext(ctx).Where("created_at < ?", accessBefore).Delete(&model.AccessLog{}).Error; err != nil {
		return err
	}
	if err := s.DB.WithContext(ctx).Where("created_at < ?", auditBefore).Delete(&model.AuditLog{}).Error; err != nil {
		return err
	}
	if err := s.DB.WithContext(ctx).Where("expires_at < ?", time.Now()).Delete(&model.Session{}).Error; err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Where("expires_at < ?", time.Now()).Delete(&model.PasskeyChallenge{}).Error
}

func (s *Store) ClearAccessLogs(ctx context.Context) (int64, error) {
	result := s.DB.WithContext(ctx).
		Session(&gorm.Session{AllowGlobalUpdate: true}).
		Delete(&model.AccessLog{})
	return result.RowsAffected, result.Error
}

func (s *Store) ClearAuditLogs(ctx context.Context) (int64, error) {
	result := s.DB.WithContext(ctx).
		Session(&gorm.Session{AllowGlobalUpdate: true}).
		Delete(&model.AuditLog{})
	return result.RowsAffected, result.Error
}

func (s *Store) StartCleanupLoop(ctx context.Context) {
	timer := time.NewTimer(s.cleanupInterval())
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			if err := s.Cleanup(ctx); err != nil {
				fmt.Printf("cleanup failed: %v\n", err)
			}
			timer.Reset(s.cleanupInterval())
		case <-s.cleanupWake:
			resetTimer(timer, s.cleanupInterval())
		case <-ctx.Done():
			return
		}
	}
}

func (s *Store) cleanupInterval() time.Duration {
	hours := s.SettingInt(settings.CleanupIntervalHours, 6)
	if hours < 1 || hours > 168 {
		hours = 6
	}
	return time.Duration(hours) * time.Hour
}

func (s *Store) NotifyCleanupScheduleChanged() {
	if s.cleanupWake == nil {
		return
	}
	select {
	case s.cleanupWake <- struct{}{}:
	default:
	}
}

func resetTimer(timer *time.Timer, duration time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(duration)
}

func (s *Store) SettingInt(key string, fallback int) int {
	var setting model.Setting
	if err := s.DB.Where("key = ?", key).First(&setting).Error; err != nil {
		return fallback
	}
	var value int
	if _, err := fmt.Sscanf(setting.Value, "%d", &value); err != nil || value < 1 {
		return fallback
	}
	return value
}

func HashToken(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
