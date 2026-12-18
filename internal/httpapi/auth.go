package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/store"
	"golang.org/x/crypto/bcrypt"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input loginRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	var user model.User
	if err := s.store.DB.Where("username = ? AND active = ?", input.Username, true).First(&user).Error; err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(input.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	if err := s.createSession(w, r, user); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	s.audit(&user.ID, "login", "session", "", s.clientIP(r), nil)
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request, user model.User) error {
	token := randomToken(32)
	ttl := s.sessionTTL()
	expiresAt := time.Now().Add(ttl)
	session := model.Session{
		TokenHash: store.HashToken(token),
		UserID:    user.ID,
		IP:        s.clientIP(r),
		UserAgent: r.UserAgent(),
		ExpiresAt: expiresAt,
	}
	if err := s.store.DB.Create(&session).Error; err != nil {
		return err
	}
	setSessionCookie(w, r, token, expiresAt, ttl)
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if token := sessionToken(r); token != "" {
		_ = s.store.DB.Delete(&model.Session{}, "token_hash = ?", store.HashToken(token)).Error
	}
	clearSessionCookie(w, r)
	if user := currentUser(r); user.ID != 0 {
		s.audit(&user.ID, "logout", "session", "", s.clientIP(r), nil)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, currentUser(r))
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := s.authenticate(w, r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		ctx := contextWithUser(r, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (model.User, bool) {
	token := sessionToken(r)
	viaCookie := false
	if cookie, err := r.Cookie("shorturl_session"); err == nil && cookie.Value != "" && cookie.Value == token {
		viaCookie = true
	}
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-API-Key"))
	}
	if token == "" {
		return model.User{}, false
	}

	var session model.Session
	if err := s.store.DB.Preload("User").Where("token_hash = ? AND expires_at > ?", store.HashToken(token), time.Now()).First(&session).Error; err == nil && session.User.Active {
		s.maybeSlideSession(w, r, token, viaCookie, &session)
		return session.User, true
	}

	var key model.APIKey
	if err := s.store.DB.Where("key_hash = ? AND revoked_at IS NULL", store.HashToken(token)).First(&key).Error; err != nil {
		return model.User{}, false
	}
	var user model.User
	if err := s.store.DB.Where("id = ? AND active = ?", key.UserID, true).First(&user).Error; err != nil {
		return model.User{}, false
	}
	now := time.Now()
	_ = s.store.DB.Model(&key).Update("last_used_at", &now).Error
	return user, true
}

func (s *Server) maybeSlideSession(w http.ResponseWriter, r *http.Request, token string, viaCookie bool, session *model.Session) {
	if !s.settingsSnapshot().SessionSlidingTTL {
		return
	}
	ttl := s.sessionTTL()
	now := time.Now()
	if session.ExpiresAt.Sub(now) >= ttl/2 {
		return
	}
	expiresAt := now.Add(ttl)
	if err := s.store.DB.Model(&model.Session{}).Where("token_hash = ?", session.TokenHash).Update("expires_at", expiresAt).Error; err != nil {
		return
	}
	session.ExpiresAt = expiresAt
	if viaCookie {
		setSessionCookie(w, r, token, expiresAt, ttl)
	}
}

func sessionToken(r *http.Request) string {
	if cookie, err := r.Cookie("shorturl_session"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(authorization, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
	}
	return ""
}

func sessionTokenHash(r *http.Request) string {
	token := sessionToken(r)
	if token == "" {
		return ""
	}
	return store.HashToken(token)
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "shorturl_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expiresAt time.Time, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     "shorturl_session",
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

func contextWithUser(r *http.Request, user model.User) context.Context {
	return context.WithValue(r.Context(), userContextKey, user)
}

func currentUser(r *http.Request) model.User {
	user, _ := r.Context().Value(userContextKey).(model.User)
	return user
}

func isAdmin(user model.User) bool {
	return user.Role == "admin"
}
