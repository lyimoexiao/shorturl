package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"shorturl/internal/model"
)

type Store struct {
	DB *gorm.DB
}

func Open(path string) (*Store, error) {
	database, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := database.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		return nil, fmt.Errorf("enable sqlite wal: %w", err)
	}
	return &Store{DB: database}, nil
}

func (s *Store) Migrate() error {
	if err := s.DB.AutoMigrate(&model.User{}, &model.Session{}, &model.Link{}, &model.APIKey{}, &model.AuditLog{}, &model.AccessLog{}, &model.Setting{}, &model.Plugin{}, &model.PluginSecret{}); err != nil {
		return err
	}
	defaults := []model.Setting{
		{Key: "access_retention_days", Value: "90"},
		{Key: "audit_retention_days", Value: "365"},
		{Key: "session_ttl_hours", Value: "24"},
	}
	for _, setting := range defaults {
		if err := s.DB.Where("key = ?", setting.Key).FirstOrCreate(&setting).Error; err != nil {
			return err
		}
	}
	return nil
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
	accessRetention := s.SettingInt("access_retention_days", 90)
	auditRetention := s.SettingInt("audit_retention_days", 365)
	accessBefore := time.Now().AddDate(0, 0, -accessRetention)
	auditBefore := time.Now().AddDate(0, 0, -auditRetention)
	if err := s.DB.WithContext(ctx).Where("created_at < ?", accessBefore).Delete(&model.AccessLog{}).Error; err != nil {
		return err
	}
	if err := s.DB.WithContext(ctx).Where("created_at < ?", auditBefore).Delete(&model.AuditLog{}).Error; err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Where("expires_at < ?", time.Now()).Delete(&model.Session{}).Error
}

func (s *Store) StartCleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := s.Cleanup(ctx); err != nil {
				fmt.Printf("cleanup failed: %v\n", err)
			}
		case <-ctx.Done():
			return
		}
	}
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
