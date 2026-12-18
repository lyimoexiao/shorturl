package httpapi

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"shorturl/internal/model"
)

type linkRequest struct {
	Code                 string                 `json:"code"`
	DestinationURL       string                 `json:"destination_url"`
	RoutingMode          string                 `json:"routing_mode"`
	Targets              []model.RedirectTarget `json:"targets"`
	ProbeEnabled         *bool                  `json:"probe_enabled,omitempty"`
	ProbeIntervalSeconds int                    `json:"probe_interval_seconds"`
	ProbeStatusCodes     []int                  `json:"probe_status_codes"`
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
	for _, link := range links {
		result = append(result, toLinkResponse(link, s.config.ServerURL))
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) createLink(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	var input linkRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	targets, destinationURL, routingMode, probeSeconds, message := prepareLinkTargets(input)
	if message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	statusCodes, statusMessage := prepareProbeStatusCodes(input.ProbeStatusCodes)
	if statusMessage != "" {
		writeError(w, http.StatusBadRequest, statusMessage)
		return
	}

	code := input.Code
	if code == "" {
		code = randomCode(7)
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
	s.audit(&current.ID, "create", "link", link.Code, clientIP(r), map[string]any{
		"destination_url":    link.DestinationURL,
		"routing_mode":       link.RoutingMode,
		"target_count":       len(targets),
		"probe_enabled":      probeEnabled,
		"probe_status_codes": statusCodes,
	})
	writeJSON(w, http.StatusCreated, toLinkResponse(link, s.config.ServerURL))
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
	targets, destinationURL, routingMode, probeSeconds, message := prepareLinkTargets(input)
	if message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	statusCodes, statusMessage := prepareProbeStatusCodes(input.ProbeStatusCodes)
	if statusMessage != "" {
		writeError(w, http.StatusBadRequest, statusMessage)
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
	s.audit(&current.ID, "update", "link", strconv.FormatUint(id, 10), clientIP(r), nil)
	writeJSON(w, http.StatusOK, toLinkResponse(link, s.config.ServerURL))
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
	s.audit(&current.ID, "delete", "link", id, clientIP(r), nil)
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
		s.cache.Set("link:"+code, link)
	}

	if !link.Active || (link.ExpiresAt != nil && link.ExpiresAt.Before(time.Now())) {
		country := ""
		if s.geo != nil {
			country = s.geo.Country(clientIP(r))
		}
		s.recordAccess(link, r, http.StatusForbidden, "", country)
		http.Error(w, "link is unavailable", http.StatusForbidden)
		return
	}

	target, allowed, country := s.resolveTarget(link, r)
	status := http.StatusFound
	if !allowed {
		status = http.StatusForbidden
		target = ""
	}
	s.recordAccess(link, r, status, target, country)
	if target == "" {
		http.Error(w, "link is unavailable", status)
		return
	}
	http.Redirect(w, r, target, status)
}

func (s *Server) resolveTarget(link model.Link, r *http.Request) (string, bool, string) {
	rules := parseRules(link.RulesJSON)
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].Priority > rules[j].Priority })
	country := ""
	if s.geo != nil {
		country = s.geo.Country(clientIP(r))
	}
	target := s.baseTarget(link)
	if target == "" {
		target = link.DestinationURL
	}
	ua := r.UserAgent()
	referrer := r.Referer()
	uaHasAllow, uaAllowed := false, false
	refHasAllow, refAllowed := false, false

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
			return "", false, country
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "deny") {
			return "", false, country
		}
		if ruleType == "ua" && strings.EqualFold(rule.Mode, "allow") {
			uaAllowed = true
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "allow") {
			refAllowed = true
		}
		if rule.TargetURL != "" && validURL(rule.TargetURL) {
			target = rule.TargetURL
		}
	}
	if uaHasAllow && !uaAllowed {
		return "", false, country
	}
	if refHasAllow && !refAllowed {
		return "", false, country
	}
	return target, true, country
}

func (s *Server) recordAccess(link model.Link, r *http.Request, status int, target, country string) {
	entry := model.AccessLog{
		LinkID:      link.ID,
		Code:        link.Code,
		Status:      status,
		TargetURL:   target,
		IP:          clientIP(r),
		CountryCode: country,
		UserAgent:   r.UserAgent(),
		Referer:     r.Referer(),
		CreatedAt:   time.Now(),
	}
	if user := currentUser(r); user.ID != 0 {
		entry.UserID = &user.ID
	}
	_ = s.store.DB.Create(&entry).Error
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
