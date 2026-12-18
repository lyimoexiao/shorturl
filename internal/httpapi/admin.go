package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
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
	current := currentUser(r)
	if !isAdmin(current) {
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
	s.audit(&current.ID, "create", "user", input.Username, clientIP(r), nil)
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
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
	nextRole := user.Role
	if input.Role != "" {
		if input.Role != "admin" && input.Role != "member" {
			writeError(w, http.StatusBadRequest, "role must be admin or member")
			return
		}
		nextRole = input.Role
	}
	nextActive := user.Active
	if input.Active != nil {
		nextActive = *input.Active
	}
	if user.Role == "admin" && user.Active && (nextRole != "admin" || !nextActive) {
		var otherActiveAdmins int64
		if err := s.store.DB.Model(&model.User{}).Where("role = ? AND active = ? AND id <> ?", "admin", true, user.ID).Count(&otherActiveAdmins).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not check administrator count")
			return
		}
		if otherActiveAdmins == 0 {
			writeError(w, http.StatusBadRequest, "at least one active administrator is required")
			return
		}
	}
	passwordChanged := input.Password != ""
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
	user.Role = nextRole
	user.Active = nextActive
	if err := s.store.DB.Save(&user).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not update user")
		return
	}
	if passwordChanged {
		query := s.store.DB.Where("user_id = ?", user.ID)
		if cookie, err := r.Cookie("shorturl_session"); err == nil && current.ID == user.ID {
			query = query.Where("token_hash <> ?", store.HashToken(cookie.Value))
		}
		_ = query.Delete(&model.Session{}).Error
	}
	s.audit(&current.ID, "update", "user", strconv.FormatUint(id, 10), clientIP(r), nil)
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	current := currentUser(r)
	if uint(id) == current.ID {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	var user model.User
	if err := s.store.DB.First(&user, id).Error; err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if user.Role == "admin" && user.Active {
		var otherActiveAdmins int64
		if err := s.store.DB.Model(&model.User{}).Where("role = ? AND active = ? AND id <> ?", "admin", true, user.ID).Count(&otherActiveAdmins).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not check administrator count")
			return
		}
		if otherActiveAdmins == 0 {
			writeError(w, http.StatusBadRequest, "at least one active administrator is required")
			return
		}
	}

	var links []model.Link
	err = s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("owner_id = ?", user.ID).Find(&links).Error; err != nil {
			return err
		}
		linkIDs := make([]uint, 0, len(links))
		for _, link := range links {
			linkIDs = append(linkIDs, link.ID)
		}
		if len(linkIDs) > 0 {
			if err := tx.Where("link_id IN ?", linkIDs).Delete(&model.AccessLog{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id IN ?", linkIDs).Delete(&model.Link{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("user_id = ?", user.ID).Delete(&model.APIKey{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", user.ID).Delete(&model.Session{}).Error; err != nil {
			return err
		}
		return tx.Delete(&user).Error
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete user")
		return
	}
	for _, link := range links {
		s.cache.Delete("link:" + link.Code)
		s.resolver.Reset(link.Code)
	}
	if len(links) > 0 && s.plugins != nil {
		s.plugins.ClearResolveCache()
	}
	s.audit(&current.ID, "delete", "user", strconv.FormatUint(id, 10), clientIP(r), map[string]any{"username": user.Username})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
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
	current := currentUser(r)
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid api key id")
		return
	}
	query := s.store.DB.Where("id = ?", id)
	if !isAdmin(current) {
		query = query.Where("user_id = ?", current.ID)
	}
	var key model.APIKey
	if err := query.First(&key).Error; err != nil {
		writeError(w, http.StatusNotFound, "api key not found")
		return
	}
	if key.RevokedAt == nil {
		now := time.Now()
		if err := s.store.DB.Model(&key).Update("revoked_at", &now).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not revoke api key")
			return
		}
		s.audit(&current.ID, "revoke", "api_key", strconv.FormatUint(id, 10), clientIP(r), nil)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) deleteAPIKey(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid api key id")
		return
	}
	query := s.store.DB.Where("id = ?", id)
	if !isAdmin(current) {
		query = query.Where("user_id = ?", current.ID)
	}
	var key model.APIKey
	if err := query.First(&key).Error; err != nil {
		writeError(w, http.StatusNotFound, "api key not found")
		return
	}
	if key.RevokedAt == nil {
		writeError(w, http.StatusBadRequest, "revoke api key before deleting")
		return
	}
	if err := s.store.DB.Delete(&key).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete api key")
		return
	}
	s.audit(&current.ID, "delete", "api_key", strconv.FormatUint(id, 10), clientIP(r), map[string]any{"name": key.Name, "prefix": key.Prefix})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type auditLogResponse struct {
	model.AuditLog
	Username string `json:"username,omitempty"`
}

func (s *Server) auditLogs(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	params, err := parsePagination(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := paginate[model.AuditLog](s.store.DB.WithContext(r.Context()).Model(&model.AuditLog{}), params)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load audit logs")
		return
	}
	logs := page.Items

	userIDs := make([]uint, 0, len(logs))
	seen := make(map[uint]struct{}, len(logs))
	for _, entry := range logs {
		if entry.UserID == nil || *entry.UserID == 0 {
			continue
		}
		if _, exists := seen[*entry.UserID]; exists {
			continue
		}
		seen[*entry.UserID] = struct{}{}
		userIDs = append(userIDs, *entry.UserID)
	}
	usernames := make(map[uint]string, len(userIDs))
	if len(userIDs) > 0 {
		var users []model.User
		if err := s.store.DB.Select("id", "username").Where("id IN ?", userIDs).Find(&users).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not load audit log users")
			return
		}
		for _, user := range users {
			usernames[user.ID] = user.Username
		}
	}

	result := make([]auditLogResponse, 0, len(logs))
	for _, entry := range logs {
		item := auditLogResponse{AuditLog: entry}
		if entry.UserID != nil {
			item.Username = usernames[*entry.UserID]
		}
		result = append(result, item)
	}
	writeJSON(w, http.StatusOK, paginatedResponse[auditLogResponse]{
		Items:    result,
		Total:    page.Total,
		Page:     page.Page,
		PageSize: page.PageSize,
	})
}

func (s *Server) accessLogs(w http.ResponseWriter, r *http.Request) {
	params, err := parsePagination(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := paginate[model.AccessLog](s.accessLogScope(r), params)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load access logs")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) accessLogScope(r *http.Request) *gorm.DB {
	query := s.store.DB.WithContext(r.Context()).Model(&model.AccessLog{})
	current := currentUser(r)
	if isAdmin(current) {
		return query
	}
	ownedLinks := s.store.DB.WithContext(r.Context()).Model(&model.Link{}).Select("id").Where("owner_id = ?", current.ID)
	return query.Where("link_id IN (?)", ownedLinks)
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	var total int64
	if err := s.accessLogScope(r).Count(&total).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not calculate statistics")
		return
	}
	var unique int64
	if err := s.accessLogScope(r).Distinct("ip").Count(&unique).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not calculate statistics")
		return
	}
	top := make([]struct {
		Code  string `json:"code"`
		Count int64  `json:"count"`
	}, 0, 10)
	if err := s.accessLogScope(r).Select("code, COUNT(*) AS count").Group("code").Order("count DESC").Limit(10).Scan(&top).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not calculate statistics")
		return
	}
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
