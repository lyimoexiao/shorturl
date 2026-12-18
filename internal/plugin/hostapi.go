package plugin

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/lyimoexiao/shorturl/internal/linkutil"
)

type httpHandlePayload struct {
	OK           bool   `json:"ok"`
	Status       int    `json:"status"`
	ContentType  string `json:"content_type"`
	Body         string `json:"body"`
	CacheControl string `json:"cache_control,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	Message      string `json:"message,omitempty"`
}

var allowedHTTPContextKeys = map[string]bool{
	"plugin_id":        true,
	"plugin_base_path": true,
	"admin":            true,
	"host":             true,
	"request_host":     true,
	"base_url":         true,
}

func filterHTTPContext(manifest Manifest, context map[string]any) map[string]any {
	result := make(map[string]any, len(context))
	for key, value := range context {
		if allowedHTTPContextKeys[key] || (manifest.HasPermission("request.read") && allowedRequestContextKeys[key]) {
			result[key] = value
		}
	}
	return result
}

func (s *Service) AdminPages() []AdminPageView {
	pages := make([]AdminPageView, 0)
	for _, entry := range s.enabledPlugins("http.handle") {
		for _, page := range entry.manifest.AdminPages {
			pages = append(pages, AdminPageView{
				PluginID:    entry.record.ID,
				PluginName:  entry.record.Name,
				Key:         page.Key,
				Title:       page.Title,
				Route:       page.Route,
				Menu:        page.Menu,
				Description: page.Description,
				FrameURL:    "/__shorturl/admin/plugins/" + entry.record.ID + page.Route,
			})
		}
	}
	return pages
}

func (s *Service) HandleHTTP(ctx context.Context, id string, input HTTPHandleInput) (HTTPHandleResult, error) {
	record, manifest, config, secrets, err := s.loadState(id)
	if err != nil {
		return HTTPHandleResult{}, err
	}
	if !record.Enabled {
		return HTTPHandleResult{}, newError(ErrorDisabled, "plugin is disabled")
	}
	if !manifest.HasExtension("http.handle") {
		return HTTPHandleResult{}, newError(ErrorNotFound, "plugin does not handle HTTP requests")
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return HTTPHandleResult{}, newError(ErrorNotConfigured, "plugin configuration is incomplete")
	}
	input.Context = filterHTTPContext(manifest, input.Context)
	runtime, err := s.runtimeFor(ctx, record, manifest, config, secrets)
	if err != nil {
		return HTTPHandleResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	var payload httpHandlePayload
	if err := runtime.call(ctx, "http_handle", input, &payload); err != nil {
		return HTTPHandleResult{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	if !payload.OK {
		code := payload.ErrorCode
		if code == "" {
			code = ErrorUnavailable
		}
		message := sanitizeMessage(redactSecrets(payload.Message, secrets))
		if message == "" {
			message = "plugin HTTP handler failed"
		}
		return HTTPHandleResult{}, newError(code, message)
	}
	status := payload.Status
	if status == 0 {
		status = 200
	}
	if status < 200 || status > 499 {
		return HTTPHandleResult{}, newError(ErrorUnavailable, "plugin returned an invalid HTTP status")
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(payload.ContentType, ";")[0]))
	switch contentType {
	case "text/html", "application/json", "text/plain":
	default:
		return HTTPHandleResult{}, newError(ErrorUnavailable, "plugin returned an unsupported content type")
	}
	body := redactSecrets(payload.Body, secrets)
	if len(body) > MaxPageHTMLBytes || !utf8.ValidString(body) {
		return HTTPHandleResult{}, newError(ErrorUnavailable, "plugin returned an invalid response body")
	}
	if contentType == "text/html" && strings.TrimSpace(body) == "" {
		return HTTPHandleResult{}, newError(ErrorUnavailable, "plugin returned an empty HTML page")
	}
	cacheControl := strings.ToLower(strings.TrimSpace(payload.CacheControl))
	if cacheControl != "" && cacheControl != "no-store" {
		cacheControl = ""
	}
	return HTTPHandleResult{
		Status:       status,
		ContentType:  contentType,
		Body:         body,
		CacheControl: cacheControl,
	}, nil
}

func (s *Service) AllowedDomains() (map[string]bool, bool) {
	allowed := make(map[string]bool)
	hasRegistry := false
	for _, entry := range s.enabledPlugins("domain.registry") {
		hasRegistry = true
		secrets, err := s.loadSecrets(entry.record.ID)
		if err != nil {
			continue
		}
		config := decodeConfig(entry.record.ConfigJSON)
		if err := validateCompleteConfig(entry.manifest, config, secrets); err != nil {
			continue
		}
		field, ok := entry.manifest.ConfigField("domains")
		if !ok || field.Type != "list" {
			continue
		}
		items, ok := toListItemMaps(config[field.Key])
		if !ok {
			continue
		}
		for _, item := range items {
			raw, _ := item["domain"].(string)
			if domain, valid := linkutil.NormalizeDomain(raw); valid {
				allowed[domain] = true
			}
		}
	}
	return allowed, hasRegistry
}

func (s *Service) ValidateDomainAllowed(domain string) error {
	if domain == "" {
		return nil
	}
	normalized, valid := linkutil.NormalizeDomain(domain)
	if !valid {
		return newError(ErrorInvalid, "domain is invalid")
	}
	allowed, hasRegistry := s.AllowedDomains()
	if hasRegistry && !allowed[normalized] {
		return newError(ErrorForbidden, "domain is not configured in the enabled domain plugin")
	}
	return nil
}
