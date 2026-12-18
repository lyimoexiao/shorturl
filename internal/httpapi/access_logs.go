package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
	"gorm.io/gorm"
)

const (
	maxLogIPFilterLength              = 64
	maxAccessLogRegionFilterLength    = 128
	maxAccessLogUserAgentFilterLength = 512
	maxAccessLogRefererFilterLength   = 2048
)

var countryCodeFilterPattern = regexp.MustCompile(`^[A-Za-z]{2}$`)

type accessLogFilters struct {
	Code        string
	Status      int
	IP          string
	CountryCode string
	Province    string
	City        string
	County      string
	UserAgent   string
	Referer     string
	StartTime   *time.Time
	EndTime     *time.Time
}

func (s *Server) accessLogs(w http.ResponseWriter, r *http.Request) {
	params, err := parsePagination(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	filters, err := parseAccessLogFilters(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := paginate[model.AccessLog](applyAccessLogFilters(s.accessLogScope(r), filters), params)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load access logs")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) clearAccessLogs(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	deleted, err := s.store.ClearAccessLogs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear access logs")
		return
	}
	s.audit(&current.ID, "clear", "access_log", "", s.clientIP(r), map[string]any{"deleted": deleted})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "deleted": deleted})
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

func parseAccessLogFilters(query url.Values) (accessLogFilters, error) {
	var filters accessLogFilters
	var err error

	code, present, err := logQueryValue(query, "code")
	if err != nil {
		return accessLogFilters{}, err
	}
	if present {
		if !codePattern.MatchString(code) {
			return accessLogFilters{}, fmt.Errorf("invalid code filter")
		}
		filters.Code = code
	}

	statusValue, present, err := logQueryValue(query, "status")
	if err != nil {
		return accessLogFilters{}, err
	}
	if present {
		status, parseErr := strconv.Atoi(statusValue)
		if parseErr != nil {
			return accessLogFilters{}, fmt.Errorf("invalid status filter")
		}
		if status < 100 || status > 599 {
			return accessLogFilters{}, fmt.Errorf("status filter must be between 100 and 599")
		}
		filters.Status = status
	}

	filters.IP, err = logTextFilter(query, "ip", maxLogIPFilterLength)
	if err != nil {
		return accessLogFilters{}, err
	}

	countryCode, present, err := logQueryValue(query, "country_code")
	if err != nil {
		return accessLogFilters{}, err
	}
	if present {
		if !countryCodeFilterPattern.MatchString(countryCode) {
			return accessLogFilters{}, fmt.Errorf("country_code filter must be a two-letter ISO code")
		}
		filters.CountryCode = strings.ToUpper(countryCode)
	}

	filters.Province, err = logTextFilter(query, "province", maxAccessLogRegionFilterLength)
	if err != nil {
		return accessLogFilters{}, err
	}
	filters.City, err = logTextFilter(query, "city", maxAccessLogRegionFilterLength)
	if err != nil {
		return accessLogFilters{}, err
	}
	filters.County, err = logTextFilter(query, "county", maxAccessLogRegionFilterLength)
	if err != nil {
		return accessLogFilters{}, err
	}

	filters.UserAgent, err = logTextFilter(query, "user_agent", maxAccessLogUserAgentFilterLength)
	if err != nil {
		return accessLogFilters{}, err
	}
	filters.Referer, err = logTextFilter(query, "referer", maxAccessLogRefererFilterLength)
	if err != nil {
		return accessLogFilters{}, err
	}

	filters.StartTime, err = parseLogTimeFilter(query, "start_time")
	if err != nil {
		return accessLogFilters{}, err
	}
	filters.EndTime, err = parseLogTimeFilter(query, "end_time")
	if err != nil {
		return accessLogFilters{}, err
	}
	if filters.StartTime != nil && filters.EndTime != nil && filters.StartTime.After(*filters.EndTime) {
		return accessLogFilters{}, fmt.Errorf("start_time must not be after end_time")
	}

	return filters, nil
}

func logTextFilter(query url.Values, key string, maxLength int) (string, error) {
	value, present, err := logQueryValue(query, key)
	if err != nil || !present {
		return "", err
	}
	if len(value) > maxLength {
		return "", fmt.Errorf("%s filter must not exceed %d bytes", key, maxLength)
	}
	return value, nil
}

func logQueryValue(query url.Values, key string) (string, bool, error) {
	values, exists := query[key]
	if !exists {
		return "", false, nil
	}
	if len(values) != 1 {
		return "", false, fmt.Errorf("invalid %s filter", key)
	}
	value := strings.TrimSpace(values[0])
	if value == "" {
		return "", false, fmt.Errorf("invalid %s filter", key)
	}
	return value, true, nil
}

func parseLogTimeFilter(query url.Values, key string) (*time.Time, error) {
	value, present, err := logQueryValue(query, key)
	if err != nil || !present {
		return nil, err
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, fmt.Errorf("invalid %s filter", key)
	}
	// SQLite stores timestamps in the server's local offset; keep lexical range
	// comparisons aligned so the created_at index remains usable.
	local := parsed.In(time.Local)
	return &local, nil
}

func applyAccessLogFilters(query *gorm.DB, filters accessLogFilters) *gorm.DB {
	if filters.Code != "" {
		query = query.Where("code = ?", filters.Code)
	}
	if filters.Status != 0 {
		query = query.Where("status = ?", filters.Status)
	}
	if filters.IP != "" {
		query = query.Where("ip LIKE ? ESCAPE '\\'", containsLikePattern(filters.IP))
	}
	if filters.CountryCode != "" {
		query = query.Where("country_code = ?", filters.CountryCode)
	}
	if filters.Province != "" {
		query = query.Where("province LIKE ? ESCAPE '\\'", containsLikePattern(filters.Province))
	}
	if filters.City != "" {
		query = query.Where("city LIKE ? ESCAPE '\\'", containsLikePattern(filters.City))
	}
	if filters.County != "" {
		query = query.Where("county LIKE ? ESCAPE '\\'", containsLikePattern(filters.County))
	}
	if filters.UserAgent != "" {
		query = query.Where("user_agent LIKE ? ESCAPE '\\'", containsLikePattern(filters.UserAgent))
	}
	if filters.Referer != "" {
		query = query.Where("referer LIKE ? ESCAPE '\\'", containsLikePattern(filters.Referer))
	}
	if filters.StartTime != nil {
		query = query.Where("created_at >= ?", *filters.StartTime)
	}
	if filters.EndTime != nil {
		query = query.Where("created_at <= ?", *filters.EndTime)
	}
	return query
}

func containsLikePattern(value string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
	return "%" + escaped + "%"
}
