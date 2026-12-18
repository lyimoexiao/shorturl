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
	"github.com/lyimoexiao/shorturl/internal/geo"
	"github.com/lyimoexiao/shorturl/internal/linkutil"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/plugin"
	"github.com/lyimoexiao/shorturl/internal/settings"
)

type linkRequest struct {
	Code                 string                 `json:"code"`
	Domain               *string                `json:"domain,omitempty"`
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
	domain := ""
	if input.Domain != nil && strings.TrimSpace(*input.Domain) != "" {
		normalized, valid := linkutil.NormalizeDomain(*input.Domain)
		if !valid {
			writeError(w, http.StatusBadRequest, "domain is invalid")
			return
		}
		if s.plugins != nil {
			if err := s.plugins.ValidateDomainAllowed(normalized); err != nil {
				writeError(w, http.StatusForbidden, pluginTargetErrorMessage(err))
				return
			}
		}
		domain = normalized
	}
	link := model.Link{
		Code:                 code,
		Domain:               domain,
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
	s.invalidateLinkCache(link.Domain, link.Code)
	s.resolver.Reset(linkutil.SelectionKey(link.Domain, link.Code))
	s.audit(&current.ID, "create", "link", link.Code, s.clientIP(r), map[string]any{
		"destination_url":    link.DestinationURL,
		"domain":             link.Domain,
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
	oldDomain := link.Domain
	if input.Domain != nil {
		nextDomain := ""
		if strings.TrimSpace(*input.Domain) != "" {
			normalized, valid := linkutil.NormalizeDomain(*input.Domain)
			if !valid {
				writeError(w, http.StatusBadRequest, "domain is invalid")
				return
			}
			if s.plugins != nil {
				if err := s.plugins.ValidateDomainAllowed(normalized); err != nil {
					writeError(w, http.StatusForbidden, pluginTargetErrorMessage(err))
					return
				}
			}
			nextDomain = normalized
		}
		link.Domain = nextDomain
	}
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
	s.invalidateLinkCache(oldDomain, oldCode)
	s.invalidateLinkCache(link.Domain, link.Code)
	s.resolver.Reset(linkutil.SelectionKey(oldDomain, oldCode))
	s.resolver.Reset(linkutil.SelectionKey(link.Domain, link.Code))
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
	s.invalidateLinkCache(link.Domain, link.Code)
	s.resolver.Reset(linkutil.SelectionKey(link.Domain, link.Code))
	if s.plugins != nil {
		s.plugins.ClearResolveCache()
	}
	s.audit(&current.ID, "delete", "link", id, s.clientIP(r), nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	domain := requestDomain(r)
	link, found := s.findLink(r, domain, code)
	if !found {
		s.renderPluginPage(w, r, http.StatusNotFound, "not_found", map[string]any{
			"code":    code,
			"message": "短链不存在",
		}, "link not found")
		return
	}
	location := s.requestLocation(r)

	if !link.Active || (link.ExpiresAt != nil && link.ExpiresAt.Before(time.Now())) {
		s.recordAccess(link, r, http.StatusForbidden, "", location)
		s.renderPluginPage(w, r, http.StatusForbidden, "forbidden", map[string]any{
			"code":    link.Code,
			"message": "短链已停用或已过期",
		}, "link is unavailable")
		return
	}

	country := location.CountryCode
	ruleTarget, allowed := evaluateRules(link, r, country)
	if !allowed {
		s.recordAccess(link, r, http.StatusForbidden, "", location)
		s.renderPluginPage(w, r, http.StatusForbidden, "forbidden", map[string]any{
			"code":    link.Code,
			"message": "当前访问不满足短链访问规则",
		}, "link is unavailable")
		return
	}
	ip := s.clientIP(r)
	targetURL := ruleTarget
	loggedTarget := ruleTarget
	if targetURL == "" {
		selected, err := s.selectBaseTarget(r.Context(), link, country, ip)
		if err != nil {
			s.recordAccess(link, r, http.StatusServiceUnavailable, "", location)
			s.renderPluginPage(w, r, http.StatusServiceUnavailable, "error", map[string]any{
				"code":    link.Code,
				"message": "短链目标暂时不可用",
			}, "link is unavailable")
			return
		}
		targetURL = selected.URL
		loggedTarget = targetURL
		if selected.Type == "plugin" {
			resolution, err := s.resolvePluginTarget(r.Context(), selected, link, location.CountryCode, ip)
			if err != nil {
				s.recordAccess(link, r, http.StatusServiceUnavailable, "", location)
				s.renderPluginPage(w, r, http.StatusServiceUnavailable, "error", map[string]any{
					"code":    link.Code,
					"message": "短链目标解析失败",
				}, "link is unavailable")
				return
			}
			targetURL = resolution.TargetURL
			loggedTarget = plugin.SanitizeURLForLog(targetURL)
		}
	}
	if targetURL == "" {
		s.recordAccess(link, r, http.StatusServiceUnavailable, "", location)
		s.renderPluginPage(w, r, http.StatusServiceUnavailable, "error", map[string]any{
			"code":    link.Code,
			"message": "短链未配置可用目标",
		}, "link is unavailable")
		return
	}
	if s.plugins != nil {
		guardResult, err := s.evaluateGuards(r, link, targetURL, domain, location, ip)
		if err != nil {
			s.recordAccess(link, r, http.StatusServiceUnavailable, "", location)
			s.renderPluginPage(w, r, http.StatusServiceUnavailable, "error", map[string]any{
				"code":    link.Code,
				"message": "访问校验暂时不可用",
			}, "link is unavailable")
			return
		}
		switch guardResult.Action {
		case "page":
			s.recordAccess(link, r, http.StatusOK, loggedTarget, location)
			writeHTMLPage(w, http.StatusOK, guardResult.HTML)
			return
		case "deny":
			s.recordAccess(link, r, http.StatusForbidden, "", location)
			message := guardResult.Message
			if message == "" {
				message = "当前访问被插件拒绝"
			}
			s.renderPluginPage(w, r, http.StatusForbidden, "forbidden", map[string]any{
				"code":    link.Code,
				"message": message,
			}, "link is unavailable")
			return
		}
	}
	s.recordAccess(link, r, http.StatusFound, loggedTarget, location)
	http.Redirect(w, r, targetURL, http.StatusFound)
}

func (s *Server) findLink(r *http.Request, domain, code string) (model.Link, bool) {
	if domain != "" {
		if value, ok := s.cache.Get(linkutil.CacheKey(domain, code)); ok {
			if link, ok := value.(model.Link); ok {
				return link, true
			}
		}
		if _, hit := s.cache.Get(linkutil.MissKey(domain, code)); !hit {
			var link model.Link
			if err := s.store.DB.WithContext(r.Context()).Where("domain = ? AND code = ?", domain, code).First(&link).Error; err == nil {
				s.cacheLink(link)
				return link, true
			}
			s.cacheDomainMiss(domain, code)
		}
	}
	if value, ok := s.cache.Get(linkutil.CacheKey("", code)); ok {
		if link, ok := value.(model.Link); ok {
			return link, true
		}
	}
	var link model.Link
	if err := s.store.DB.WithContext(r.Context()).Where("domain = ? AND code = ?", "", code).First(&link).Error; err != nil {
		return model.Link{}, false
	}
	s.cacheLink(link)
	return link, true
}

func (s *Server) evaluateGuards(r *http.Request, link model.Link, targetURL, domain string, location geo.Location, ip string) (plugin.GuardResult, error) {
	context := map[string]any{
		"link_code":    link.Code,
		"code":         link.Code,
		"target_url":   targetURL,
		"country_code": location.CountryCode,
		"client_ip":    ip,
		"user_agent":   r.UserAgent(),
		"referer":      r.Referer(),
		"path":         r.URL.Path,
		"method":       r.Method,
		"host":         domain,
		"base_url":     s.publicBaseURL(r),
	}
	cleared := func(pluginID string, revision uint) bool {
		cookie, err := r.Cookie(challengeCookieName(pluginID))
		if err != nil {
			return false
		}
		return s.plugins.ValidateChallengeCookie(pluginID, revision, cookie.Value, time.Now())
	}
	return s.plugins.EvaluateGuards(r.Context(), context, cleared)
}

func (s *Server) renderPluginPage(w http.ResponseWriter, r *http.Request, status int, page string, context map[string]any, fallbackMessage string) {
	if s.plugins != nil {
		merged := map[string]any{
			"status":   status,
			"path":     r.URL.Path,
			"host":     requestDomain(r),
			"base_url": s.publicBaseURL(r),
		}
		for key, value := range context {
			merged[key] = value
		}
		result, err := s.plugins.RenderPage(r.Context(), page, merged)
		if err == nil && result.Handled {
			writeHTMLPage(w, status, result.HTML)
			return
		}
	}
	if fallbackMessage == "" {
		fallbackMessage = http.StatusText(status)
	}
	http.Error(w, fallbackMessage, status)
}

func writeHTMLPage(w http.ResponseWriter, status int, html string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(html))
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
		Domain:      requestDomain(r),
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
	s.cacheLinkWithKey(link, linkutil.CacheKey(link.Domain, link.Code))
}

func (s *Server) cacheLinkWithKey(link model.Link, key string) {
	ttl := time.Duration(s.settingsSnapshot().CacheTTLSeconds) * time.Second
	if link.CacheTTLSeconds > 0 {
		ttl = time.Duration(link.CacheTTLSeconds) * time.Second
	}
	if ttl <= 0 {
		return
	}
	s.cache.SetTTL(key, link, ttl)
}

func (s *Server) cacheDomainMiss(domain, code string) {
	ttl := time.Duration(s.settingsSnapshot().CacheTTLSeconds) * time.Second
	if ttl <= 0 {
		return
	}
	s.cache.SetTTL(linkutil.MissKey(domain, code), true, ttl)
}

func (s *Server) invalidateLinkCache(domain, code string) {
	s.cache.Delete(linkutil.CacheKey(domain, code))
	s.cache.Delete(linkutil.MissKey(domain, code))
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
