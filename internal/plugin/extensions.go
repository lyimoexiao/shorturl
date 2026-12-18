package plugin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lyimoexiao/shorturl/internal/model"
)

const (
	MaxPageHTMLBytes    = 512 << 10
	maxChallengeToken   = 4096
	maxBrowsePath       = 4096
	maxBrowsePageSize   = 100
	maxBrowseSources    = 32
	maxBrowseEntries    = 200
	defaultClearanceTTL = 30 * time.Minute
	minClearanceTTL     = time.Minute
	maxClearanceTTL     = 24 * time.Hour
)

type pageRenderInput struct {
	Page    string         `json:"page"`
	Context map[string]any `json:"context,omitempty"`
}

type pageRenderPayload struct {
	OK      bool   `json:"ok"`
	Handled bool   `json:"handled"`
	HTML    string `json:"html,omitempty"`
	Message string `json:"message,omitempty"`
}

type guardInput struct {
	Context map[string]any `json:"context"`
}

type guardPayload struct {
	Action    string `json:"action"`
	HTML      string `json:"html,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	Message   string `json:"message,omitempty"`
}

type ruleInput struct {
	RuleConfig map[string]any `json:"rule_config"`
	Context    map[string]any `json:"context"`
}

type rulePayload struct {
	Action    string `json:"action"`
	Matched   bool   `json:"matched,omitempty"`
	HTML      string `json:"html,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	Message   string `json:"message,omitempty"`
}

type challengeVerifyInput struct {
	Token   string         `json:"token"`
	Context map[string]any `json:"context,omitempty"`
}

type challengeVerifyPayload struct {
	OK                  bool   `json:"ok"`
	ClearanceTTLSeconds *int   `json:"clearance_ttl_seconds,omitempty"`
	ErrorCode           string `json:"error_code,omitempty"`
	Message             string `json:"message,omitempty"`
}

type browsePayload struct {
	OK        bool           `json:"ok"`
	Sources   []BrowseSource `json:"sources,omitempty"`
	Source    string         `json:"source,omitempty"`
	Path      string         `json:"path,omitempty"`
	Parent    string         `json:"parent,omitempty"`
	Entries   []BrowseEntry  `json:"entries,omitempty"`
	Total     int64          `json:"total,omitempty"`
	Page      int            `json:"page,omitempty"`
	PageSize  int            `json:"page_size,omitempty"`
	ErrorCode string         `json:"error_code,omitempty"`
	Message   string         `json:"message,omitempty"`
}

type challengeCookiePayload struct {
	PluginID  string `json:"p"`
	Revision  uint   `json:"r"`
	ExpiresAt int64  `json:"e"`
}

var allowedRequestContextKeys = map[string]bool{
	"link_code":    true,
	"code":         true,
	"target_url":   true,
	"country_code": true,
	"client_ip":    true,
	"user_agent":   true,
	"referer":      true,
	"path":         true,
	"method":       true,
	"host":         true,
	"base_url":     true,
}

var alwaysPageContextKeys = map[string]bool{
	"page":     true,
	"status":   true,
	"code":     true,
	"path":     true,
	"host":     true,
	"base_url": true,
	"message":  true,
}

func deriveChallengeKey(secretKey []byte) []byte {
	hasher := sha256.New()
	hasher.Write([]byte("shorturl:challenge-cookie:v1:"))
	hasher.Write(secretKey)
	return hasher.Sum(nil)
}

func filterRequestContext(manifest Manifest, context map[string]any) map[string]any {
	if !manifest.HasPermission("request.read") || len(context) == 0 {
		return map[string]any{}
	}
	result := make(map[string]any, len(context))
	for key, value := range context {
		if allowedRequestContextKeys[key] {
			result[key] = value
		}
	}
	return result
}

func filterPageContext(manifest Manifest, context map[string]any) map[string]any {
	result := make(map[string]any, len(context))
	for key, value := range context {
		if alwaysPageContextKeys[key] || (manifest.HasPermission("request.read") && allowedRequestContextKeys[key]) {
			result[key] = value
		}
	}
	return result
}

func (s *Service) enabledPlugins(extension string) []struct {
	record   model.Plugin
	manifest Manifest
} {
	var records []model.Plugin
	if err := s.store.DB.Where("enabled = ?", true).Order("installed_at ASC, id ASC").Find(&records).Error; err != nil {
		return nil
	}
	result := make([]struct {
		record   model.Plugin
		manifest Manifest
	}, 0, len(records))
	for _, record := range records {
		manifest, err := parseStoredManifest(record)
		if err != nil || !manifest.HasExtension(extension) {
			continue
		}
		result = append(result, struct {
			record   model.Plugin
			manifest Manifest
		}{record: record, manifest: manifest})
	}
	return result
}

func (s *Service) RenderPage(ctx context.Context, page string, context map[string]any) (PageRenderResult, error) {
	for _, entry := range s.enabledPlugins("page.render") {
		secrets, err := s.loadSecrets(entry.record.ID)
		if err != nil {
			continue
		}
		config := decodeConfig(entry.record.ConfigJSON)
		if err := validateCompleteConfig(entry.manifest, config, secrets); err != nil {
			continue
		}
		runtime, err := s.runtimeFor(ctx, entry.record, entry.manifest, config, secrets)
		if err != nil {
			continue
		}
		pageContext := filterPageContext(entry.manifest, context)
		pageContext["page"] = page
		pageContext["plugin_base_path"] = "/__shorturl/plugins/" + entry.record.ID
		var payload pageRenderPayload
		if err := runtime.call(ctx, "page_render", pageRenderInput{Page: page, Context: pageContext}, &payload); err != nil {
			continue
		}
		if !payload.OK || !payload.Handled {
			continue
		}
		html := redactSecrets(payload.HTML, secrets)
		if !validHTMLPayload(html) {
			continue
		}
		return PageRenderResult{Handled: true, HTML: html, PluginID: entry.record.ID}, nil
	}
	return PageRenderResult{}, nil
}

func (s *Service) EvaluateGuards(ctx context.Context, context map[string]any, cleared func(pluginID string, revision uint) bool, skip ...map[string]bool) (GuardResult, error) {
	var skipped map[string]bool
	if len(skip) > 0 {
		skipped = skip[0]
	}
	for _, entry := range s.enabledPlugins("request.guard") {
		if skipped[entry.record.ID] {
			continue
		}
		secrets, err := s.loadSecrets(entry.record.ID)
		if err != nil {
			return GuardResult{}, newError(ErrorUnavailable, "could not load plugin secrets")
		}
		config := decodeConfig(entry.record.ConfigJSON)
		if err := validateCompleteConfig(entry.manifest, config, secrets); err != nil {
			return GuardResult{}, newError(ErrorNotConfigured, "plugin configuration is incomplete")
		}
		runtime, err := s.runtimeFor(ctx, entry.record, entry.manifest, config, secrets)
		if err != nil {
			return GuardResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
		}
		guardContext := filterRequestContext(entry.manifest, context)
		guardContext["plugin_id"] = entry.record.ID
		guardContext["clearance"] = cleared != nil && cleared(entry.record.ID, entry.record.ConfigRevision)
		guardContext["challenge_endpoint"] = "/__shorturl/challenge/verify"
		guardContext["plugin_base_path"] = "/__shorturl/plugins/" + entry.record.ID
		var payload guardPayload
		if err := runtime.call(ctx, "request_guard", guardInput{Context: guardContext}, &payload); err != nil {
			return GuardResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
		}
		action := strings.ToLower(strings.TrimSpace(payload.Action))
		if action == "" {
			action = "allow"
		}
		switch action {
		case "allow":
			continue
		case "page":
			html := redactSecrets(payload.HTML, secrets)
			if !validHTMLPayload(html) {
				return GuardResult{}, newError(ErrorUnavailable, "plugin returned an invalid page")
			}
			return GuardResult{Action: "page", HTML: html, PluginID: entry.record.ID}, nil
		case "deny":
			return GuardResult{
				Action:   "deny",
				PluginID: entry.record.ID,
				Message:  sanitizeMessage(redactSecrets(payload.Message, secrets)),
			}, nil
		case "error":
			message := payload.Message
			if message == "" {
				message = "plugin request guard failed"
			}
			return GuardResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(message, secrets)))
		default:
			return GuardResult{}, newError(ErrorUnavailable, "plugin returned an invalid guard action")
		}
	}
	return GuardResult{Action: "allow"}, nil
}

func (s *Service) EvaluateRule(ctx context.Context, id string, ruleConfig map[string]any, context map[string]any, cleared func(pluginID string, revision uint) bool) (RuleResult, error) {
	record, manifest, config, secrets, err := s.loadState(id)
	if err != nil {
		return RuleResult{}, err
	}
	if !record.Enabled {
		return RuleResult{}, newError(ErrorDisabled, "plugin is disabled")
	}
	if !manifest.HasExtension("rule.evaluate") {
		return RuleResult{}, newError(ErrorNotFound, "plugin does not support rule evaluation")
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return RuleResult{}, newError(ErrorNotConfigured, "plugin configuration is incomplete")
	}
	normalizedRule := ApplyDefaults(manifest.RuleFields, ruleConfig)
	if err := ValidateConfigValues(manifest.RuleFields, normalizedRule, nil); err != nil {
		return RuleResult{}, newError(ErrorInvalid, err.Error())
	}
	runtime, err := s.runtimeFor(ctx, record, manifest, config, secrets)
	if err != nil {
		return RuleResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	ruleContext := filterRequestContext(manifest, context)
	ruleContext["plugin_id"] = record.ID
	ruleContext["clearance"] = cleared != nil && cleared(record.ID, record.ConfigRevision)
	ruleContext["challenge_endpoint"] = "/__shorturl/challenge/verify"
	ruleContext["plugin_base_path"] = "/__shorturl/plugins/" + record.ID
	var payload rulePayload
	if err := runtime.call(ctx, "rule_evaluate", ruleInput{RuleConfig: normalizedRule, Context: ruleContext}, &payload); err != nil {
		return RuleResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	action := strings.ToLower(strings.TrimSpace(payload.Action))
	if action == "" {
		action = "allow"
	}
	switch action {
	case "allow":
		return RuleResult{Action: "allow", Matched: payload.Matched, PluginID: record.ID}, nil
	case "page":
		html := redactSecrets(payload.HTML, secrets)
		if !validHTMLPayload(html) {
			return RuleResult{}, newError(ErrorUnavailable, "plugin returned an invalid page")
		}
		return RuleResult{
			Action:   "page",
			Matched:  payload.Matched,
			HTML:     html,
			PluginID: record.ID,
			Message:  sanitizeMessage(redactSecrets(payload.Message, secrets)),
		}, nil
	case "deny":
		return RuleResult{
			Action:   "deny",
			Matched:  payload.Matched,
			PluginID: record.ID,
			Message:  sanitizeMessage(redactSecrets(payload.Message, secrets)),
		}, nil
	case "error":
		message := payload.Message
		if message == "" {
			message = "plugin rule evaluation failed"
		}
		return RuleResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(message, secrets)))
	default:
		return RuleResult{}, newError(ErrorUnavailable, "plugin returned an invalid rule action")
	}
}

func (s *Service) VerifyChallenge(ctx context.Context, id, token string, context map[string]any) (ChallengeResult, error) {
	record, manifest, config, secrets, err := s.loadState(id)
	if err != nil {
		return ChallengeResult{}, err
	}
	if !record.Enabled {
		return ChallengeResult{}, newError(ErrorDisabled, "plugin is disabled")
	}
	if !manifest.HasExtension("challenge.verify") {
		return ChallengeResult{}, newError(ErrorNotFound, "challenge plugin is not available")
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return ChallengeResult{}, newError(ErrorNotConfigured, "plugin configuration is incomplete")
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > maxChallengeToken {
		return ChallengeResult{}, newError(ErrorInvalid, "challenge token is invalid")
	}
	runtime, err := s.runtimeFor(ctx, record, manifest, config, secrets)
	if err != nil {
		return ChallengeResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	verifyContext := filterRequestContext(manifest, context)
	verifyContext["plugin_id"] = record.ID
	var payload challengeVerifyPayload
	if err := runtime.call(ctx, "challenge_verify", challengeVerifyInput{Token: token, Context: verifyContext}, &payload); err != nil {
		return ChallengeResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	if !payload.OK {
		code := payload.ErrorCode
		if code == "" {
			code = ErrorForbidden
		}
		message := sanitizeMessage(redactSecrets(payload.Message, secrets))
		if message == "" {
			message = "challenge verification failed"
		}
		return ChallengeResult{}, newError(code, message)
	}
	ttlSeconds := int(defaultClearanceTTL / time.Second)
	if payload.ClearanceTTLSeconds != nil {
		ttlSeconds = *payload.ClearanceTTLSeconds
	}
	if ttlSeconds < int(minClearanceTTL/time.Second) {
		ttlSeconds = int(minClearanceTTL / time.Second)
	}
	if ttlSeconds > int(maxClearanceTTL/time.Second) {
		ttlSeconds = int(maxClearanceTTL / time.Second)
	}
	return ChallengeResult{ClearanceTTLSeconds: ttlSeconds, ConfigRevision: record.ConfigRevision}, nil
}

func (s *Service) IssueChallengeCookie(pluginID string, revision uint, ttl time.Duration) (string, error) {
	if ttl < minClearanceTTL {
		ttl = minClearanceTTL
	}
	if ttl > maxClearanceTTL {
		ttl = maxClearanceTTL
	}
	payload, err := json.Marshal(challengeCookiePayload{
		PluginID:  pluginID,
		Revision:  revision,
		ExpiresAt: time.Now().Add(ttl).Unix(),
	})
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	signature := signChallengeValue(s.challengeKey, encoded)
	return encoded + "." + signature, nil
}

func (s *Service) ValidateChallengeCookie(pluginID string, revision uint, value string, now time.Time) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	expected := signChallengeValue(s.challengeKey, parts[0])
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var payload challengeCookiePayload
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return false
	}
	if payload.PluginID != pluginID || payload.Revision != revision {
		return false
	}
	return payload.ExpiresAt > now.Unix()
}

func signChallengeValue(key []byte, value string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Service) Browse(ctx context.Context, id string, input BrowseInput, admin bool) (BrowseResult, error) {
	record, manifest, config, secrets, err := s.loadState(id)
	if err != nil {
		return BrowseResult{}, err
	}
	if !record.Enabled {
		return BrowseResult{}, newError(ErrorDisabled, "plugin is disabled")
	}
	if !admin && !record.MemberUsable {
		return BrowseResult{}, newError(ErrorForbidden, "plugin is not available to members")
	}
	if !manifest.HasExtension("resource.browse") {
		return BrowseResult{}, newError(ErrorNotFound, "plugin does not support resource browsing")
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return BrowseResult{}, newError(ErrorNotConfigured, "plugin configuration is incomplete")
	}
	input.Source = strings.TrimSpace(input.Source)
	if len(input.Source) > 64 || strings.ContainsAny(input.Source, "\x00\r\n") {
		return BrowseResult{}, newError(ErrorInvalid, "invalid browse source")
	}
	input.Path = strings.TrimSpace(input.Path)
	if input.Path == "" {
		input.Path = "/"
	}
	if len(input.Path) > maxBrowsePath || strings.ContainsAny(input.Path, "\x00\r\n") {
		return BrowseResult{}, newError(ErrorInvalid, "invalid browse path")
	}
	if input.Page < 1 {
		input.Page = 1
	}
	if input.Page > 10000 {
		return BrowseResult{}, newError(ErrorInvalid, "page must not exceed 10000")
	}
	if input.PageSize < 1 {
		input.PageSize = 50
	}
	if input.PageSize > maxBrowsePageSize {
		input.PageSize = maxBrowsePageSize
	}
	runtime, err := s.runtimeFor(ctx, record, manifest, config, secrets)
	if err != nil {
		return BrowseResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	var payload browsePayload
	if err := runtime.call(ctx, "browse_list", input, &payload); err != nil {
		return BrowseResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	if !payload.OK {
		code := payload.ErrorCode
		if code == "" {
			code = ErrorUnavailable
		}
		message := sanitizeMessage(redactSecrets(payload.Message, secrets))
		if message == "" {
			message = "resource browse failed"
		}
		return BrowseResult{}, newError(code, message)
	}
	result := BrowseResult{
		Source:   strings.TrimSpace(payload.Source),
		Path:     payload.Path,
		Parent:   payload.Parent,
		Total:    payload.Total,
		Page:     payload.Page,
		PageSize: payload.PageSize,
		Sources:  make([]BrowseSource, 0, len(payload.Sources)),
		Entries:  make([]BrowseEntry, 0, len(payload.Entries)),
	}
	if result.Source == "" {
		result.Source = input.Source
	}
	if result.Path == "" {
		result.Path = input.Path
	}
	if result.Page < 1 {
		result.Page = input.Page
	}
	if result.PageSize < 1 {
		result.PageSize = input.PageSize
	}
	for _, source := range payload.Sources {
		if len(result.Sources) >= maxBrowseSources {
			break
		}
		id := strings.TrimSpace(source.ID)
		label := strings.TrimSpace(source.Label)
		if id == "" || len(id) > 64 || len(label) > 128 || strings.ContainsAny(id+label, "\x00\r\n") {
			continue
		}
		if label == "" {
			label = id
		}
		result.Sources = append(result.Sources, BrowseSource{ID: id, Label: label})
	}
	for _, entry := range payload.Entries {
		if len(result.Entries) >= maxBrowseEntries {
			break
		}
		name := strings.TrimSpace(entry.Name)
		path := entry.Path
		if name == "" || len(name) > 512 || path == "" || len(path) > maxBrowsePath || strings.ContainsRune(name, 0) || strings.ContainsRune(path, 0) {
			continue
		}
		entry.Name = name
		entry.Selectable = !entry.IsDir
		if len(entry.Modified) > 64 {
			entry.Modified = entry.Modified[:64]
		}
		result.Entries = append(result.Entries, entry)
	}
	return result, nil
}

func validHTMLPayload(html string) bool {
	if strings.TrimSpace(html) == "" || len(html) > MaxPageHTMLBytes {
		return false
	}
	return utf8.ValidString(html)
}
