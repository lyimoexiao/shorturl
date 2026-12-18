package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lyimoexiao/shorturl/internal/model"
)

type sessionResponse struct {
	ID        string    `json:"id"`
	UserID    uint      `json:"user_id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	IP        string    `json:"ip,omitempty"`
	UserAgent string    `json:"user_agent,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Current   bool      `json:"current"`
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	query := s.store.DB.Preload("User").Where("expires_at > ?", time.Now()).Order("created_at DESC")
	if !isAdmin(current) {
		query = query.Where("user_id = ?", current.ID)
	}
	var sessions []model.Session
	if err := query.Find(&sessions).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load sessions")
		return
	}
	currentHash := sessionTokenHash(r)
	result := make([]sessionResponse, 0, len(sessions))
	for _, session := range sessions {
		result = append(result, sessionResponse{
			ID:        session.TokenHash,
			UserID:    session.UserID,
			Username:  session.User.Username,
			Role:      session.User.Role,
			IP:        session.IP,
			UserAgent: session.UserAgent,
			CreatedAt: session.CreatedAt,
			ExpiresAt: session.ExpiresAt,
			Current:   session.TokenHash == currentHash,
		})
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) revokeSession(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	tokenHash := strings.TrimSpace(chi.URLParam(r, "id"))
	if tokenHash == "" {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	query := s.store.DB.Preload("User").Where("token_hash = ?", tokenHash)
	if !isAdmin(current) {
		query = query.Where("user_id = ?", current.ID)
	}
	var session model.Session
	if err := query.First(&session).Error; err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if err := s.store.DB.Where("token_hash = ?", session.TokenHash).Delete(&model.Session{}).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke session")
		return
	}
	if session.TokenHash == sessionTokenHash(r) {
		clearSessionCookie(w, r)
	}
	label := session.TokenHash
	if len(label) > 12 {
		label = label[:12]
	}
	s.audit(&current.ID, "revoke", "session", label, s.clientIP(r), map[string]any{"user_id": session.UserID, "username": session.User.Username})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
