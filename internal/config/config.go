package config

import (
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type Config struct {
	ListenAddr      string
	DataDir         string
	ServerURL       string
	AdminUsername   string
	AdminPassword   string
	GeoIPDB         string
	PluginDir       string
	SecretKey       string
	SessionTTL      time.Duration
	AccessRetention time.Duration
	AuditRetention  time.Duration
}

func Load() Config {
	dataDir := env("DATA_DIR", "./data")
	return Config{
		ListenAddr:      env("LISTEN_ADDR", ":8080"),
		DataDir:         dataDir,
		ServerURL:       env("SERVER_URL", ""),
		AdminUsername:   env("ADMIN_USERNAME", "admin"),
		AdminPassword:   env("ADMIN_PASSWORD", "admin123456"),
		GeoIPDB:         geoIPDBPath(dataDir),
		PluginDir:       env("PLUGIN_DIR", filepath.Join(dataDir, "plugins")),
		SecretKey:       env("SHORTURL_SECRET_KEY", ""),
		SessionTTL:      durationHours(envInt("SESSION_TTL_HOURS", 24)),
		AccessRetention: durationDays(envInt("ACCESS_RETENTION_DAYS", 90)),
		AuditRetention:  durationDays(envInt("AUDIT_RETENTION_DAYS", 365)),
	}
}

func geoIPDBPath(dataDir string) string {
	if value := os.Getenv("GEOIP_DB"); value != "" {
		return value
	}
	candidates := []string{"shorturl-geo.mmdb", "GeoLite2-City.mmdb", "GeoLite2-Country.mmdb"}
	for _, name := range candidates {
		path := filepath.Join(dataDir, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return filepath.Join(dataDir, "shorturl-geo.mmdb")
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value, err := strconv.Atoi(env(key, strconv.Itoa(fallback)))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

func durationHours(value int) time.Duration { return time.Duration(value) * time.Hour }
func durationDays(value int) time.Duration  { return time.Duration(value) * 24 * time.Hour }
