package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lyimoexiao/shorturl/internal/linkutil"
	"github.com/lyimoexiao/shorturl/internal/plugin"
)

const (
	maxPluginHTTPBody  = 64 << 10
	maxPluginHTTPQuery = 2048
	maxChallengeBody   = 16 << 10
)

type challengeTokenRequest struct {
	PluginID string `json:"plugin_id"`
	Code     string `json:"code"`
	Token    string `json:"token"`
}

func (s *Server) homePage(w http.ResponseWriter, r *http.Request) {
	if s.plugins != nil {
		result, err := s.plugins.RenderPage(r.Context(), "home", map[string]any{
			"status":   http.StatusOK,
			"path":     "/",
			"host":     requestDomain(r),
			"base_url": s.publicBaseURL(r),
		})
		if err == nil && result.Handled {
			writeHTMLPage(w, http.StatusOK, result.HTML)
			return
		}
	}
	s.renderPluginPage(w, r, http.StatusNotFound, "not_found", map[string]any{
		"message": "页面不存在",
	}, "404 page not found")
}

func (s *Server) pluginPages(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.plugins.AdminPages())
}

func (s *Server) browsePlugin(w http.ResponseWriter, r *http.Request) {
	if !s.pluginServiceAvailable(w) {
		return
	}
	var input plugin.BrowseInput
	if !decodeOptionalJSON(w, r, &input) {
		return
	}
	result, err := s.plugins.Browse(r.Context(), chi.URLParam(r, "id"), input, isAdmin(currentUser(r)))
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) verifyChallenge(w http.ResponseWriter, r *http.Request) {
	if !s.pluginServiceAvailable(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxChallengeBody)
	var input challengeTokenRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	input.PluginID = strings.TrimSpace(input.PluginID)
	input.Code = strings.TrimSpace(input.Code)
	if input.PluginID == "" || !linkutil.ValidCode(input.Code) {
		writeError(w, http.StatusBadRequest, "plugin_id and code are required")
		return
	}
	domain := requestDomain(r)
	link, found := s.findLink(r, domain, input.Code)
	if !found {
		writeError(w, http.StatusNotFound, "link not found")
		return
	}
	if !link.Active || (link.ExpiresAt != nil && link.ExpiresAt.Before(time.Now())) {
		writeError(w, http.StatusForbidden, "link is unavailable")
		return
	}
	location := s.requestLocation(r)
	context := map[string]any{
		"link_code":    link.Code,
		"code":         link.Code,
		"country_code": location.CountryCode,
		"client_ip":    s.clientIP(r),
		"user_agent":   r.UserAgent(),
		"referer":      r.Referer(),
		"path":         r.URL.Path,
		"method":       r.Method,
		"host":         domain,
		"base_url":     s.publicBaseURL(r),
	}
	result, err := s.plugins.VerifyChallenge(r.Context(), input.PluginID, input.Token, context)
	if err != nil {
		writePluginError(w, err)
		return
	}
	cookieValue, err := s.plugins.IssueChallengeCookie(input.PluginID, result.ConfigRevision, time.Duration(result.ClearanceTTLSeconds)*time.Second)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not issue challenge clearance")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     challengeCookieName(input.PluginID),
		Value:    cookieValue,
		Path:     "/",
		MaxAge:   result.ClearanceTTLSeconds,
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) pluginPublicHTTP(w http.ResponseWriter, r *http.Request) {
	s.handlePluginHTTP(w, r, false)
}

func (s *Server) pluginAdminHTTP(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	s.handlePluginHTTP(w, r, true)
}

func (s *Server) handlePluginHTTP(w http.ResponseWriter, r *http.Request, admin bool) {
	if !s.pluginServiceAvailable(w) {
		return
	}
	id := chi.URLParam(r, "id")
	if len(r.URL.RawQuery) > maxPluginHTTPQuery {
		writeError(w, http.StatusBadRequest, "query string is too long")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPluginHTTPBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read request body")
		return
	}
	if len(body) > maxPluginHTTPBody {
		writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		return
	}
	rest := strings.TrimLeft(chi.URLParam(r, "*"), "/")
	path := "/" + rest
	basePath := "/__shorturl/plugins/" + id
	context := map[string]any{
		"plugin_id":        id,
		"admin":            admin,
		"host":             requestDomain(r),
		"request_host":     r.Host,
		"base_url":         s.publicBaseURL(r),
		"plugin_base_path": basePath,
	}
	if admin {
		basePath = "/__shorturl/admin/plugins/" + id
		context["plugin_base_path"] = basePath
	}
	ctx := r.Context()
	if admin {
		current := currentUser(r)
		ctx = plugin.WithAuditActor(ctx, current.ID, s.clientIP(r))
	}
	result, err := s.plugins.HandleHTTP(ctx, id, plugin.HTTPHandleInput{
		Method:      r.Method,
		Path:        path,
		Query:       r.URL.RawQuery,
		Body:        string(body),
		ContentType: r.Header.Get("Content-Type"),
		Context:     context,
	})
	if err != nil {
		writePluginError(w, err)
		return
	}
	contentType := result.ContentType
	if contentType == "text/html" || contentType == "text/plain" {
		contentType += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(result.Status)
	_, _ = io.WriteString(w, result.Body)
}

func challengeCookieName(pluginID string) string {
	sum := sha256.Sum256([]byte(pluginID))
	return "shorturl_challenge_" + hex.EncodeToString(sum[:4])
}

func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(firstForwardedValue(r.Header.Get("X-Forwarded-Proto")), "https")
}
