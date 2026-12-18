package httpapi

import (
	"net/http"
	"time"

	"github.com/lyimoexiao/shorturl/internal/settings"
)

func (s *Server) reloadRuntimeSettings() {
	rows, err := s.store.AllSettings()
	if err != nil {
		rows = nil
	}
	values := settings.Parse(rows)
	s.runtime.Store(&values)
	if s.cache != nil {
		s.cache.SetDefaultTTL(time.Duration(values.CacheTTLSeconds) * time.Second)
		s.cache.SetMaxEntries(values.CacheMaxEntries)
	}
	if s.resolver != nil {
		s.resolver.SetTimeout(time.Duration(values.ProbeTimeoutMS) * time.Millisecond)
	}
}

func (s *Server) settingsSnapshot() settings.Values {
	if value := s.runtime.Load(); value != nil {
		return *value
	}
	return settings.Parse(nil)
}

func (s *Server) publicBaseURL(r *http.Request) string {
	configured := s.settingsSnapshot().ServerURL
	if configured == "" {
		configured = s.config.ServerURL
	}
	return publicBaseURL(r, configured)
}

func (s *Server) sessionTTL() time.Duration {
	hours := s.settingsSnapshot().SessionTTLHours
	if hours < 1 {
		hours = int(s.config.SessionTTL / time.Hour)
	}
	if hours < 1 {
		hours = 24
	}
	return time.Duration(hours) * time.Hour
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	result, err := s.store.AllSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load settings")
		return
	}
	for _, definition := range settings.Definitions() {
		if _, exists := result[definition.Key]; !exists {
			result[definition.Key] = definition.Default
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	var input map[string]string
	if !decodeJSON(w, r, &input) {
		return
	}
	normalized := make(map[string]string, len(input))
	for key, value := range input {
		if !settings.IsKnown(key) {
			continue
		}
		next, err := settings.Normalize(key, value)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		normalized[key] = next
	}
	effective := settings.Defaults()
	existing, err := s.store.AllSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load settings")
		return
	}
	for key, value := range existing {
		effective[key] = value
	}
	for key, value := range normalized {
		effective[key] = value
	}
	if effective[settings.ClientIPSource] == settings.ClientIPCustom && effective[settings.ClientIPHeader] == "" {
		writeError(w, http.StatusBadRequest, "client_ip_header is required when client_ip_source is custom")
		return
	}
	if err := s.store.SetSettings(normalized); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update settings")
		return
	}
	s.reloadRuntimeSettings()
	s.store.NotifyCleanupScheduleChanged()
	if s.resolver != nil {
		s.resolver.ResetAll()
	}
	user := currentUser(r)
	s.audit(&user.ID, "update", "settings", "", s.clientIP(r), normalized)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
