package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/lyimoexiao/shorturl/internal/linkutil"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/settings"
)

var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)

type linkResponse struct {
	ID                   uint                   `json:"id"`
	Code                 string                 `json:"code"`
	Domain               string                 `json:"domain"`
	ShortURL             string                 `json:"short_url"`
	DestinationURL       string                 `json:"destination_url"`
	RoutingMode          string                 `json:"routing_mode"`
	Targets              []model.RedirectTarget `json:"targets"`
	ProbeEnabled         bool                   `json:"probe_enabled"`
	ProbeIntervalSeconds int                    `json:"probe_interval_seconds"`
	ProbeStatusCodes     []int                  `json:"probe_status_codes"`
	CacheTTLSeconds      int                    `json:"cache_ttl_seconds"`
	OwnerID              uint                   `json:"owner_id"`
	Active               bool                   `json:"active"`
	CreatedAt            time.Time              `json:"created_at"`
	ExpiresAt            *time.Time             `json:"expires_at,omitempty"`
	Rules                []model.Rule           `json:"rules"`
}

func toLinkResponse(link model.Link, serverURL string) linkResponse {
	var rules []model.Rule
	_ = json.Unmarshal([]byte(link.RulesJSON), &rules)
	if rules == nil {
		rules = []model.Rule{}
	}
	targets := linkTargets(link)
	destinationURL := ""
	for _, target := range targets {
		if target.Type == "url" && target.URL != "" {
			destinationURL = target.URL
			break
		}
	}
	if len(targets) == 0 {
		destinationURL = link.DestinationURL
	}
	routingMode := linkRoutingMode(link, len(targets))
	shortURL := strings.TrimRight(serverURL, "/") + "/" + link.Code
	if link.Domain != "" {
		scheme := "https"
		if parsed, err := url.Parse(serverURL); err == nil && parsed.Scheme != "" {
			scheme = parsed.Scheme
		}
		shortURL = scheme + "://" + link.Domain + "/" + link.Code
	}
	return linkResponse{
		ID:                   link.ID,
		Code:                 link.Code,
		Domain:               link.Domain,
		ShortURL:             shortURL,
		DestinationURL:       destinationURL,
		RoutingMode:          routingMode,
		Targets:              targets,
		ProbeEnabled:         linkProbeEnabled(link, routingMode),
		ProbeIntervalSeconds: linkProbeInterval(link),
		ProbeStatusCodes:     linkProbeStatusCodes(link),
		CacheTTLSeconds:      link.CacheTTLSeconds,
		OwnerID:              link.OwnerID,
		Active:               link.Active,
		CreatedAt:            link.CreatedAt,
		ExpiresAt:            link.ExpiresAt,
		Rules:                rules,
	}
}

func requestDomain(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if forwarded := firstForwardedValue(r.Header.Get("X-Forwarded-Host")); forwarded != "" {
		host = forwarded
	}
	scheme := "http"
	if isSecureRequest(r) {
		scheme = "https"
	}
	return linkutil.NormalizeRequestHost(host, scheme)
}

func publicBaseURL(r *http.Request, configured string) string {
	if value := strings.TrimSpace(configured); value != "" {
		return strings.TrimRight(value, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.ToLower(firstForwardedValue(r.Header.Get("X-Forwarded-Proto"))); proto == "http" || proto == "https" {
		scheme = proto
	}
	host := firstForwardedValue(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

func firstForwardedValue(value string) string {
	return strings.TrimSpace(strings.Split(value, ",")[0])
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	if err := json.Unmarshal(body, target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func validURL(value string) bool {
	parsed, err := url.ParseRequestURI(value)
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}

func randomToken(size int) string {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buffer)
}

func randomCode(size int) string {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	token := randomToken(size)
	result := make([]byte, size)
	for i := range result {
		result[i] = alphabet[int(token[i])%len(alphabet)]
	}
	return string(result)
}

func clientIP(r *http.Request) string {
	return clientIPForSource(r, settings.ClientIPAuto, "")
}

func clientIPForSource(r *http.Request, source, customHeader string) string {
	headers := []string{"CF-Connecting-IP", "X-Real-IP", "X-Forwarded-For"}
	switch source {
	case settings.ClientIPRemote:
		headers = nil
	case settings.ClientIPCloudflare:
		headers = []string{"CF-Connecting-IP"}
	case settings.ClientIPXRealIP:
		headers = []string{"X-Real-IP"}
	case settings.ClientIPXForwardedFor:
		headers = []string{"X-Forwarded-For"}
	case settings.ClientIPCustom:
		if customHeader != "" {
			headers = []string{customHeader}
		} else {
			headers = nil
		}
	}
	for _, header := range headers {
		if value := firstForwardedValue(r.Header.Get(header)); value != "" {
			return value
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (s *Server) clientIP(r *http.Request) string {
	values := s.settingsSnapshot()
	return clientIPForSource(r, values.ClientIPSource, values.ClientIPHeader)
}

func matchPattern(pattern, value string) bool {
	if pattern == "" {
		return false
	}
	if strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") {
		expression, err := regexp.Compile(strings.TrimSuffix(strings.TrimPrefix(pattern, "/"), "/"))
		return err == nil && expression.MatchString(value)
	}
	return strings.Contains(strings.ToLower(value), strings.ToLower(pattern))
}

func marshalString(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
