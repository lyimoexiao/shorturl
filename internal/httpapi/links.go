package httpapi

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"shorturl/internal/geo"
	"shorturl/internal/model"
	"shorturl/internal/plugin"
	"shorturl/internal/settings"
)

type linkRequest struct {
	Code                 string                 `json:"code"`
	DestinationURL       string                 `json:"destination_url"`
	RoutingMode          string                 `json:"routing_mode"`
	Targets              []model.RedirectTarget `json:"targets"`
	ProbeEnabled         *bool                  `json:"probe_enabled,omitempty"`
	ProbeIntervalSeconds int                    `json:"probe_interval_seconds"`
	ProbeStatusCodes     []int                  `json:"probe_status_codes"`
	CacheTTLSeconds      int                    `json:"cache_ttl_seconds"`
	ExpiresAt            *time.Time             `json:"expires_at,omitempty"`
	Active               *bool                  `json:"active,omitempty"`
	Rules                []model.Rule           `json:"rules"`
}

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request) {
	query := s.store.DB.Order("id DESC")
	if !isAdmin(currentUser(r)) {
		query = query.Where("owner_id = ?", currentUser(r).ID)
	}
	var links []model.Link
	if err := query.Find(&links).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load links")
		return
	}
	result := make([]linkResponse, 0, len(links))
	baseURL := s.publicBaseURL(r)
	for _, link := range links {
		result = append(result, toLinkResponse(link, baseURL))
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) createLink(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	var input linkRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	targets, destinationURL, routingMode, probeSeconds, message := s.prepareLinkTargets(input, isAdmin(current))
	if message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	statusCodes, statusMessage := prepareProbeStatusCodes(input.ProbeStatusCodes)
	if statusMessage != "" {
		writeError(w, http.StatusBadRequest, statusMessage)
		return
	}
	if input.CacheTTLSeconds < 0 || input.CacheTTLSeconds > settings.MaxCacheTTLSeconds {
		writeError(w, http.StatusBadRequest, "cache_ttl_seconds must be between 0 and 86400")
		return
	}

	code := input.Code
	if code == "" {
		code = randomCode(s.settingsSnapshot().DefaultCodeLength)
	}
	if !codePattern.MatchString(code) {
		writeError(w, http.StatusBadRequest, "code must contain 2-64 letters, numbers, _ or -")
		return
	}
	active := true
	if input.Active != nil {
		active = *input.Active
	}
	probeEnabled := resolveProbeEnabled(input.ProbeEnabled, routingMode, false)
	link := model.Link{
		Code:                 code,
		DestinationURL:       destinationURL,
		RoutingMode:          routingMode,
		TargetsJSON:          marshalString(targets),
		ProbeEnabled:         probeEnabled,
		ProbeIntervalSeconds: probeSeconds,
		ProbeStatusCodesJSON: marshalString(statusCodes),
		CacheTTLSeconds:      input.CacheTTLSeconds,
		OwnerID:              current.ID,
		Active:               active,
		ExpiresAt:            input.ExpiresAt,
		RulesJSON:            marshalString(input.Rules),
	}
	if err := s.store.DB.Create(&link).Error; err != nil {
		writeError(w, http.StatusConflict, "code already exists or link is invalid")
		return
	}
	s.cache.Delete("link:" + link.Code)
	s.resolver.Reset(link.Code)
	s.audit(&current.ID, "create", "link", link.Code, s.clientIP(r), map[string]any{
		"destination_url":    link.DestinationURL,
		"routing_mode":       link.RoutingMode,
		"target_count":       len(targets),
		"target_types":       targetTypes(targets),
		"plugin_ids":         targetPluginIDs(targets),
		"probe_enabled":      probeEnabled,
		"probe_status_codes": statusCodes,
		"cache_ttl_seconds":  link.CacheTTLSeconds,
	})
	writeJSON(w, http.StatusCreated, toLinkResponse(link, s.publicBaseURL(r)))
}

func (s *Server) updateLink(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid link id")
		return
	}
	var input linkRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	targets, destinationURL, routingMode, probeSeconds, message := s.prepareLinkTargets(input, isAdmin(current))
	if message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	statusCodes, statusMessage := prepareProbeStatusCodes(input.ProbeStatusCodes)
	if statusMessage != "" {
		writeError(w, http.StatusBadRequest, statusMessage)
		return
	}
	if input.CacheTTLSeconds < 0 || input.CacheTTLSeconds > settings.MaxCacheTTLSeconds {
		writeError(w, http.StatusBadRequest, "cache_ttl_seconds must be between 0 and 86400")
		return
	}

	var link model.Link
	query := s.store.DB.Where("id = ?", id)
	if !isAdmin(currentUser(r)) {
		query = query.Where("owner_id = ?", currentUser(r).ID)
	}
	if err := query.First(&link).Error; err != nil {
		writeError(w, http.StatusNotFound, "link not found")
		return
	}
	code := link.Code
	if input.Code != "" {
		code = input.Code
	}
	if !codePattern.MatchString(code) {
		writeError(w, http.StatusBadRequest, "invalid code")
		return
	}
	active := link.Active
	if input.Active != nil {
		active = *input.Active
	}
	probeEnabled := resolveProbeEnabled(input.ProbeEnabled, routingMode, link.ProbeEnabled)
	oldCode := link.Code
	link.Code = code
	link.DestinationURL = destinationURL
	link.RoutingMode = routingMode
	link.TargetsJSON = marshalString(targets)
	link.ProbeEnabled = probeEnabled
	link.ProbeIntervalSeconds = probeSeconds
	link.ProbeStatusCodesJSON = marshalString(statusCodes)
	link.CacheTTLSeconds = input.CacheTTLSeconds
	link.ExpiresAt = input.ExpiresAt
	link.Active = active
	link.RulesJSON = marshalString(input.Rules)
	if err := s.store.DB.Save(&link).Error; err != nil {
		writeError(w, http.StatusConflict, "code already exists or link is invalid")
		return
	}
	s.cache.Delete("link:" + oldCode)
	s.cache.Delete("link:" + link.Code)
	s.resolver.Reset(oldCode)
	s.resolver.Reset(link.Code)
	if s.plugins != nil {
		s.plugins.ClearResolveCache()
	}
	s.audit(&current.ID, "update", "link", strconv.FormatUint(id, 10), s.clientIP(r), nil)
	writeJSON(w, http.StatusOK, toLinkResponse(link, s.publicBaseURL(r)))
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	id := chi.URLParam(r, "id")
	query := s.store.DB.Where("id = ?", id)
	if !isAdmin(current) {
		query = query.Where("owner_id = ?", current.ID)
	}
	var link model.Link
	if err := query.First(&link).Error; err != nil {
		writeError(w, http.StatusNotFound, "link not found")
		return
	}
	if err := s.store.DB.Delete(&link).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete link")
		return
	}
	s.cache.Delete("link:" + link.Code)
	s.resolver.Reset(link.Code)
	if s.plugins != nil {
		s.plugins.ClearResolveCache()
	}
	s.audit(&current.ID, "delete", "link", id, s.clientIP(r), nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	var link model.Link
	if value, ok := s.cache.Get("link:" + code); ok {
		link, _ = value.(model.Link)
	} else {
		if err := s.store.DB.Where("code = ?", code).First(&link).Error; err != nil {
			http.NotFound(w, r)
			return
		}
		s.cacheLink(link)
	}

	if !link.Active || (link.ExpiresAt != nil && link.ExpiresAt.Before(time.Now())) {
		location := s.requestLocation(r)
		s.recordAccess(link, r, http.StatusForbidden, "", location)
		http.Error(w, "link is unavailable", http.StatusForbidden)
		return
	}

	location := s.requestLocation(r)
	country := location.CountryCode
	ruleTarget, allowed := evaluateRules(link, r, country)
	if !allowed {
		s.recordAccess(link, r, http.StatusForbidden, "", location)
		http.Error(w, "link is unavailable", http.StatusForbidden)
		return
	}
	if ruleTarget != "" {
		s.recordAccess(link, r, http.StatusFound, ruleTarget, location)
		http.Redirect(w, r, ruleTarget, http.StatusFound)
		return
	}

	ip := s.clientIP(r)
	selected, err := s.selectBaseTarget(r.Context(), link, country, ip)
	if err != nil {
		s.recordAccess(link, r, http.StatusServiceUnavailable, "", location)
		http.Error(w, "link is unavailable", http.StatusServiceUnavailable)
		return
	}
	s.redirectToSelectedTarget(w, r, link, selected, location, ip)
}

func (s *Server) redirectToSelectedTarget(w http.ResponseWriter, r *http.Request, link model.Link, selected model.RedirectTarget, location geo.Location, ip string) {
	targetURL := selected.URL
	loggedTarget := targetURL
	if selected.Type == "plugin" {
		resolution, err := s.resolvePluginTarget(r.Context(), selected, link, location.CountryCode, ip)
		if err != nil {
			s.recordAccess(link, r, http.StatusServiceUnavailable, "", location)
			http.Error(w, "link is unavailable", http.StatusServiceUnavailable)
			return
		}
		targetURL = resolution.TargetURL
		loggedTarget = plugin.SanitizeURLForLog(targetURL)
	}
	if targetURL == "" {
		s.recordAccess(link, r, http.StatusServiceUnavailable, "", location)
		http.Error(w, "link is unavailable", http.StatusServiceUnavailable)
		return
	}
	s.recordAccess(link, r, http.StatusFound, loggedTarget, location)
	http.Redirect(w, r, targetURL, http.StatusFound)
}

func (s *Server) requestLocation(r *http.Request) geo.Location {
	if s.geo == nil {
		return geo.Location{}
	}
	return s.geo.Lookup(s.clientIP(r))
}

func evaluateRules(link model.Link, r *http.Request, country string) (string, bool) {
	rules := parseRules(link.RulesJSON)
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].Priority > rules[j].Priority })
	ua := r.UserAgent()
	referrer := r.Referer()
	uaHasAllow, uaAllowed := false, false
	refHasAllow, refAllowed := false, false
	override := ""

	for _, rule := range rules {
		ruleType := strings.ToLower(rule.Type)
		matched := false
		switch ruleType {
		case "geo":
			matched = strings.EqualFold(rule.CountryCode, country)
		case "ua":
			matched = matchPattern(rule.Pattern, ua)
		case "ref":
			matched = matchPattern(rule.Pattern, referrer)
		}
		if ruleType == "ua" && strings.EqualFold(rule.Mode, "allow") {
			uaHasAllow = true
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "allow") {
			refHasAllow = true
		}
		if !matched {
			continue
		}
		if ruleType == "ua" && strings.EqualFold(rule.Mode, "deny") {
			return "", false
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "deny") {
			return "", false
		}
		if ruleType == "ua" && strings.EqualFold(rule.Mode, "allow") {
			uaAllowed = true
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "allow") {
			refAllowed = true
		}
		if override == "" && rule.TargetURL != "" && validURL(rule.TargetURL) {
			override = rule.TargetURL
		}
	}
	if uaHasAllow && !uaAllowed {
		return "", false
	}
	if refHasAllow && !refAllowed {
		return "", false
	}
	return override, true
}

func (s *Server) recordAccess(link model.Link, r *http.Request, status int, target string, location geo.Location) {
	if !s.shouldRecordAccess() {
		return
	}
	entry := model.AccessLog{
		LinkID:      link.ID,
		Code:        link.Code,
		Status:      status,
		TargetURL:   target,
		IP:          s.clientIP(r),
		CountryCode: location.CountryCode,
		CountryName: location.CountryName,
		Province:    location.Province,
		City:        location.City,
		County:      location.County,
		UserAgent:   r.UserAgent(),
		Referer:     r.Referer(),
		CreatedAt:   time.Now(),
	}
	if user := currentUser(r); user.ID != 0 {
		entry.UserID = &user.ID
	}
	_ = s.store.DB.Create(&entry).Error
}

func (s *Server) shouldRecordAccess() bool {
	values := s.settingsSnapshot()
	if !values.AccessLogEnabled {
		return false
	}
	return shouldSampleAccess(values.AccessLogSampleRate)
}

func shouldSampleAccess(rate int) bool {
	if rate >= 100 {
		return true
	}
	if rate <= 0 {
		return false
	}
	return rand.IntN(100) < rate
}

func (s *Server) cacheLink(link model.Link) {
	ttl := time.Duration(s.settingsSnapshot().CacheTTLSeconds) * time.Second
	if link.CacheTTLSeconds > 0 {
		ttl = time.Duration(link.CacheTTLSeconds) * time.Second
	}
	if ttl <= 0 {
		return
	}
	s.cache.SetTTL("link:"+link.Code, link, ttl)
}

func parseRules(value string) []model.Rule {
	var rules []model.Rule
	if value == "" {
		return rules
	}
	_ = unmarshalJSON(value, &rules)
	return rules
}

func unmarshalJSON(value string, target any) error {
	return json.Unmarshal([]byte(value), target)
}
