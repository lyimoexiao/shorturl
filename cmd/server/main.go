package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/lyimoexiao/shorturl/internal/cache"
	"github.com/lyimoexiao/shorturl/internal/config"
	"github.com/lyimoexiao/shorturl/internal/geo"
	"github.com/lyimoexiao/shorturl/internal/httpapi"
	"github.com/lyimoexiao/shorturl/internal/plugin"
	"github.com/lyimoexiao/shorturl/internal/settings"
	"github.com/lyimoexiao/shorturl/internal/store"
)

func main() {
	cfg := config.Load()
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatal(err)
	}
	database, err := store.Open(filepath.Join(cfg.DataDir, "shorturl.db"))
	if err != nil {
		log.Fatal(err)
	}
	if err := database.MigrateWithDefaults(map[string]string{
		settings.SessionTTLHours:     strconv.Itoa(int(cfg.SessionTTL / time.Hour)),
		settings.AccessRetentionDays: strconv.Itoa(int(cfg.AccessRetention / (24 * time.Hour))),
		settings.AuditRetentionDays:  strconv.Itoa(int(cfg.AuditRetention / (24 * time.Hour))),
	}); err != nil {
		log.Fatal(err)
	}
	if err := database.EnsureAdmin(cfg.AdminUsername, cfg.AdminPassword); err != nil {
		log.Fatal(err)
	}

	geoLookup, err := geo.Open(cfg.GeoIPDB)
	if err != nil {
		log.Printf("geoip disabled: %v", err)
	}
	if geoLookup != nil {
		log.Printf("geoip loaded from %s (type=%s)", cfg.GeoIPDB, geoLookup.DatabaseType())
		defer geoLookup.Close()
	}

	if err := database.Cleanup(context.Background()); err != nil {
		log.Printf("initial cleanup failed: %v", err)
	}
	go database.StartCleanupLoop(context.Background())

	linkCache := cache.New(5 * time.Minute)
	server := httpapi.NewServer(cfg, database, linkCache)
	server.SetGeo(geoLookup)
	pluginService, err := plugin.NewService(database, linkCache, cfg.DataDir, cfg.PluginDir, cfg.SecretKey)
	if err != nil {
		log.Printf("plugins disabled: %v", err)
	} else {
		defer pluginService.Close()
		server.SetPlugins(pluginService)
	}
	log.Printf("shorturl listening on %s", cfg.ListenAddr)
	if err := http.ListenAndServe(cfg.ListenAddr, server.Routes()); err != nil {
		log.Fatal(err)
	}
}
