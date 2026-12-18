package httpapi

import "net/http"

func (s *Server) cacheStatus(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	writeJSON(w, http.StatusOK, s.cache.Status())
}

func (s *Server) clearCache(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	cleared := s.cache.Clear()
	if s.plugins != nil {
		s.plugins.ClearAllCaches()
	}
	s.resolver.ResetAll()
	s.audit(&current.ID, "clear", "cache", "", s.clientIP(r), map[string]any{"entries": cleared})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "cleared": cleared})
}
