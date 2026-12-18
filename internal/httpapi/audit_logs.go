package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
	"gorm.io/gorm"
)

const (
	maxAuditLogActionFilterLength       = 64
	maxAuditLogResourceTypeFilterLength = 64
	maxAuditLogResourceIDFilterLength   = 128
)

type auditLogFilters struct {
	UserID       uint
	Action       string
	ResourceType string
	ResourceID   string
	IP           string
	StartTime    *time.Time
	EndTime      *time.Time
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
	filters, err := parseAuditLogFilters(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	query := applyAuditLogFilters(s.store.DB.WithContext(r.Context()).Model(&model.AuditLog{}), filters)
	page, err := paginate[model.AuditLog](query, params)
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

func (s *Server) clearAuditLogs(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	deleted, err := s.store.ClearAuditLogs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear audit logs")
		return
	}
	s.audit(&current.ID, "clear", "audit_log", "", s.clientIP(r), map[string]any{"deleted": deleted})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "deleted": deleted})
}

func parseAuditLogFilters(query url.Values) (auditLogFilters, error) {
	var filters auditLogFilters

	userIDValue, present, err := logQueryValue(query, "user_id")
	if err != nil {
		return auditLogFilters{}, err
	}
	if present {
		parsed, parseErr := strconv.ParseInt(userIDValue, 10, 64)
		if parseErr != nil || parsed <= 0 || uint64(parsed) > uint64(^uint(0)) {
			return auditLogFilters{}, fmt.Errorf("invalid user_id filter")
		}
		filters.UserID = uint(parsed)
	}

	filters.Action, err = logTextFilter(query, "action", maxAuditLogActionFilterLength)
	if err != nil {
		return auditLogFilters{}, err
	}
	filters.ResourceType, err = logTextFilter(query, "resource_type", maxAuditLogResourceTypeFilterLength)
	if err != nil {
		return auditLogFilters{}, err
	}
	filters.ResourceID, err = logTextFilter(query, "resource_id", maxAuditLogResourceIDFilterLength)
	if err != nil {
		return auditLogFilters{}, err
	}
	filters.IP, err = logTextFilter(query, "ip", maxLogIPFilterLength)
	if err != nil {
		return auditLogFilters{}, err
	}
	filters.StartTime, err = parseLogTimeFilter(query, "start_time")
	if err != nil {
		return auditLogFilters{}, err
	}
	filters.EndTime, err = parseLogTimeFilter(query, "end_time")
	if err != nil {
		return auditLogFilters{}, err
	}
	if filters.StartTime != nil && filters.EndTime != nil && filters.StartTime.After(*filters.EndTime) {
		return auditLogFilters{}, fmt.Errorf("start_time must not be after end_time")
	}

	return filters, nil
}

func applyAuditLogFilters(query *gorm.DB, filters auditLogFilters) *gorm.DB {
	if filters.UserID != 0 {
		query = query.Where("user_id = ?", filters.UserID)
	}
	if filters.Action != "" {
		query = query.Where("action = ?", filters.Action)
	}
	if filters.ResourceType != "" {
		query = query.Where("resource_type = ?", filters.ResourceType)
	}
	if filters.ResourceID != "" {
		query = query.Where("resource_id LIKE ? ESCAPE '\\'", containsLikePattern(filters.ResourceID))
	}
	if filters.IP != "" {
		query = query.Where("ip LIKE ? ESCAPE '\\'", containsLikePattern(filters.IP))
	}
	if filters.StartTime != nil {
		query = query.Where("created_at >= ?", *filters.StartTime)
	}
	if filters.EndTime != nil {
		query = query.Where("created_at <= ?", *filters.EndTime)
	}
	return query
}
