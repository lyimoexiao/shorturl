package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
	"shorturl/internal/model"
	"shorturl/internal/store"
)

type userRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Active   *bool  `json:"active,omitempty"`
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	var users []model.User
	if err := s.store.DB.Order("id ASC").Find(&users).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load users")
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	var input userRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Username == "" || len(input.Password) < 8 {
		writeError(w, http.StatusBadRequest, "username and password of at least 8 characters are required")
		return
	}
	if input.Role == "" {
		input.Role = "member"
	}
	if input.Role != "admin" && input.Role != "member" {
		writeError(w, http.StatusBadRequest, "role must be admin or member")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not hash password")
		return
	}
	user := model.User{Username: input.Username, PasswordHash: string(hash), Role: input.Role, Active: true}
	if err := s.store.DB.Create(&user).Error; err != nil {
		writeError(w, http.StatusConflict, "username already exists")
		return
	}
	s.audit(&user.ID, "create", "user", input.Username, clientIP(r), nil)
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var input userRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	var user model.User
	if err := s.store.DB.First(&user, id).Error; err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if input.Role != "" {
		if input.Role != "admin" && input.Role != "member" {
			writeError(w, http.StatusBadRequest, "role must be admin or member")
			return
		}
		user.Role = input.Role
	}
	if input.Active != nil {
		user.Active = *input.Active
	}
	if input.Password != "" {
		if len(input.Password) < 8 {
			writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
			return
		}
		hash, hashErr := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if hashErr != nil {
			writeError(w, http.StatusInternalServerError, "could not hash password")
			return
		}
		user.PasswordHash = string(hash)
	}
	if err := s.store.DB.Save(&user).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not update user")
		return
	}
	s.audit(&user.ID, "update", "user", strconv.FormatUint(id, 10), clientIP(r), nil)
	writeJSON(w, http.StatusOK, user)
}

type apiKeyRequest struct {
	Name string `json:"name"`
}

func (s *Server) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	query := s.store.DB.Order("id DESC")
	if !isAdmin(currentUser(r)) {
		query = query.Where("user_id = ?", currentUser(r).ID)
	}
	var keys []model.APIKey
	if err := query.Find(&keys).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load api keys")
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request) {
	var input apiKeyRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	secret := "sk_" + randomToken(24)
	key := model.APIKey{
		UserID:  currentUser(r).ID,
		Name:    input.Name,
		KeyHash: store.HashToken(secret),
		Prefix:  secret[:10],
	}
	if err := s.store.DB.Create(&key).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not create api key")
		return
	}
	s.audit(&key.UserID, "create", "api_key", key.Prefix, clientIP(r), nil)
	writeJSON(w, http.StatusCreated, map[string]any{"key": secret, "metadata": key})
}

func (s *Server) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid api key id")
		return
	}
	query := s.store.DB.Where("id = ?", id)
	if !isAdmin(currentUser(r)) {
		query = query.Where("user_id = ?", currentUser(r).ID)
	}
	var key model.APIKey
	if err := query.First(&key).Error; err != nil {
		writeError(w, http.StatusNotFound, "api key not found")
		return
	}
	now := time.Now()
	if err := s.store.DB.Model(&key).Update("revoked_at", &now).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke api key")
		return
	}
	s.audit(&key.UserID, "revoke", "api_key", strconv.FormatUint(id, 10), clientIP(r), nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) auditLogs(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	var logs []model.AuditLog
	if err := s.store.DB.Order("id DESC").Limit(500).Find(&logs).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load audit logs")
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) accessLogs(w http.ResponseWriter, r *http.Request) {
	query := s.store.DB.Order("id DESC").Limit(500)
	if !isAdmin(currentUser(r)) {
		var linkIDs []uint
		if err := s.store.DB.Model(&model.Link{}).Where("owner_id = ?", currentUser(r).ID).Pluck("id", &linkIDs).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not load access logs")
			return
		}
		query = query.Where("link_id IN ?", linkIDs)
	}
	var logs []model.AccessLog
	if err := query.Find(&logs).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load access logs")
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	query := s.store.DB.Model(&model.AccessLog{})
	if !isAdmin(currentUser(r)) {
		var linkIDs []uint
		_ = s.store.DB.Model(&model.Link{}).Where("owner_id = ?", currentUser(r).ID).Pluck("id", &linkIDs).Error
		query = query.Where("link_id IN ?", linkIDs)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not calculate statistics")
		return
	}
	var unique int64
	_ = query.Distinct("ip").Count(&unique).Error
	var top []struct {
		Code  string `json:"code"`
		Count int64  `json:"count"`
	}
	_ = query.Select("code, COUNT(*) AS count").Group("code").Order("count DESC").Limit(10).Scan(&top).Error
	writeJSON(w, http.StatusOK, map[string]any{"total_visits": total, "unique_visitors": unique, "top_links": top})
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	var settings []model.Setting
	if err := s.store.DB.Order("key ASC").Find(&settings).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load settings")
		return
	}
	result := make(map[string]string, len(settings))
	for _, setting := range settings {
		result[setting.Key] = setting.Value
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
	allowed := map[string]bool{
		"access_retention_days": true,
		"audit_retention_days":  true,
		"session_ttl_hours":     true,
	}
	for key, value := range input {
		if !allowed[key] {
			continue
		}
		number, err := strconv.Atoi(value)
		if err != nil || number < 1 {
			writeError(w, http.StatusBadRequest, "retention and session settings must be positive integers")
			return
		}
		setting := model.Setting{Key: key, Value: value}
		if err := s.store.DB.Where("key = ?", key).Assign(setting).FirstOrCreate(&setting).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not update settings")
			return
		}
	}
	user := currentUser(r)
	s.audit(&user.ID, "update", "settings", "", clientIP(r), input)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
