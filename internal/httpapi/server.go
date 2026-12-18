package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/go-chi/chi/v5"
	"github.com/lyimoexiao/shorturl/internal/balancer"
	"github.com/lyimoexiao/shorturl/internal/cache"
	"github.com/lyimoexiao/shorturl/internal/config"
	"github.com/lyimoexiao/shorturl/internal/geo"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/plugin"
	"github.com/lyimoexiao/shorturl/internal/settings"
	"github.com/lyimoexiao/shorturl/internal/store"
)

type Server struct {
	config   Config
	store    *store.Store
	cache    *cache.Cache
	geo      *geo.Lookup
	plugins  *plugin.Service
	resolver *balancer.Resolver
	static   http.Handler
	runtime  atomic.Pointer[settings.Values]
}

type Config = config.Config

type contextKey string

const userContextKey contextKey = "user"

func NewServer(cfg config.Config, database *store.Store, linkCache *cache.Cache) *Server {
	server := &Server{
		config:   cfg,
		store:    database,
		cache:    linkCache,
		resolver: balancer.New(),
		static:   staticHandler(),
	}
	server.reloadRuntimeSettings()
	return server
}

func (s *Server) SetGeo(lookup *geo.Lookup) {
	s.geo = lookup
}

func (s *Server) SetPlugins(service *plugin.Service) {
	s.plugins = service
}

func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(s.requestID)
	r.Get("/health", s.health)
	r.Get("/", s.homePage)
	r.Get("/admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusMovedPermanently)
	})
	r.Handle("/admin/*", http.StripPrefix("/admin", s.static))
	r.Post("/__shorturl/challenge/verify", s.verifyChallenge)
	r.HandleFunc("/__shorturl/plugins/{id}", s.pluginPublicHTTP)
	r.HandleFunc("/__shorturl/plugins/{id}/*", s.pluginPublicHTTP)
	r.With(s.requireAuth).HandleFunc("/__shorturl/admin/plugins/{id}", s.pluginAdminHTTP)
	r.With(s.requireAuth).HandleFunc("/__shorturl/admin/plugins/{id}/*", s.pluginAdminHTTP)
	r.Route("/api", func(api chi.Router) {
		api.Post("/auth/login", s.login)
		api.Post("/auth/passkey/login/options", s.passkeyLoginOptions)
		api.Post("/auth/passkey/login/verify", s.passkeyLoginVerify)
		api.With(s.requireAuth).Post("/auth/logout", s.logout)
		api.With(s.requireAuth).Get("/auth/me", s.me)
		api.With(s.requireAuth).Get("/auth/passkeys", s.listPasskeys)
		api.With(s.requireAuth).Post("/auth/passkeys/register/options", s.passkeyRegisterOptions)
		api.With(s.requireAuth).Post("/auth/passkeys/register/verify", s.passkeyRegisterVerify)
		api.With(s.requireAuth).Delete("/auth/passkeys/{id}", s.deletePasskey)
		api.With(s.requireAuth).Get("/links", s.listLinks)
		api.With(s.requireAuth).Post("/links", s.createLink)
		api.With(s.requireAuth).Put("/links/{id}", s.updateLink)
		api.With(s.requireAuth).Delete("/links/{id}", s.deleteLink)
		api.With(s.requireAuth).Get("/users", s.listUsers)
		api.With(s.requireAuth).Post("/users", s.createUser)
		api.With(s.requireAuth).Put("/users/{id}", s.updateUser)
		api.With(s.requireAuth).Delete("/users/{id}", s.deleteUser)
		api.With(s.requireAuth).Get("/sessions", s.listSessions)
		api.With(s.requireAuth).Delete("/sessions/{id}", s.revokeSession)
		api.With(s.requireAuth).Get("/api-keys", s.listAPIKeys)
		api.With(s.requireAuth).Post("/api-keys", s.createAPIKey)
		api.With(s.requireAuth).Post("/api-keys/{id}/revoke", s.revokeAPIKey)
		api.With(s.requireAuth).Delete("/api-keys/{id}", s.deleteAPIKey)
		api.With(s.requireAuth).Get("/audit-logs", s.auditLogs)
		api.With(s.requireAuth).Delete("/audit-logs", s.clearAuditLogs)
		api.With(s.requireAuth).Get("/access-logs", s.accessLogs)
		api.With(s.requireAuth).Delete("/access-logs", s.clearAccessLogs)
		api.With(s.requireAuth).Get("/geo/lookup", s.geoLookup)
		api.With(s.requireAuth).Get("/stats", s.stats)
		api.With(s.requireAuth).Get("/settings", s.settings)
		api.With(s.requireAuth).Put("/settings", s.updateSettings)
		api.With(s.requireAuth).Get("/cache", s.cacheStatus)
		api.With(s.requireAuth).Delete("/cache", s.clearCache)
		api.With(s.requireAuth).Get("/plugins/available", s.availablePlugins)
		api.With(s.requireAuth).Get("/plugins/pages", s.pluginPages)
		api.With(s.requireAuth).Get("/plugins", s.listPlugins)
		api.With(s.requireAuth).Post("/plugins/install", s.installPlugin)
		api.With(s.requireAuth).Post("/plugins/{id}/upgrade", s.upgradePlugin)
		api.With(s.requireAuth).Put("/plugins/{id}/config", s.updatePluginConfig)
		api.With(s.requireAuth).Post("/plugins/{id}/enable", s.enablePlugin)
		api.With(s.requireAuth).Post("/plugins/{id}/disable", s.disablePlugin)
		api.With(s.requireAuth).Post("/plugins/{id}/test", s.testPlugin)
		api.With(s.requireAuth).Post("/plugins/{id}/cache/clear", s.clearPluginCache)
		api.With(s.requireAuth).Post("/plugins/{id}/browse", s.browsePlugin)
		api.With(s.requireAuth).Delete("/plugins/{id}", s.deletePlugin)
	})
	r.Get("/{code}", s.redirect)
	return r
}

func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", randomToken(8))
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func staticHandler() http.Handler {
	root := "./web/dist"
	if _, err := os.Stat(root); err != nil {
		root = "./web"
	}
	root = filepath.Clean(root)
	fileServer := http.FileServer(http.Dir(root))
	indexPath := filepath.Join(root, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		relativePath := strings.TrimPrefix(filepath.Clean("/"+r.URL.Path), string(filepath.Separator))
		filePath := filepath.Join(root, relativePath)
		if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, indexPath)
	})
}

func (s *Server) audit(userID *uint, action, resourceType, resourceID, ip string, detail any) {
	logEntry := model.AuditLog{
		UserID:       userID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		IP:           ip,
	}
	if detail != nil {
		logEntry.DetailJSON = marshalString(detail)
	}
	_ = s.store.DB.Create(&logEntry).Error
}
