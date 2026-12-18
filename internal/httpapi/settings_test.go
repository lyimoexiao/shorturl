package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/settings"
	"github.com/lyimoexiao/shorturl/internal/store"
)

func TestSettingsHandlersValidateAndPersist(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	member := createTestUser(t, server.store.DB, "member", "member")

	adminRecorder := serveHandler(t, server.settings, authorizedRequest(admin, "/api/settings"))
	if adminRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected admin settings status %d: %s", adminRecorder.Code, adminRecorder.Body.String())
	}
	defaults := decodeResponse[map[string]string](t, adminRecorder)
	if defaults[settings.CacheTTLSeconds] != "300" || defaults[settings.AccessLogEnabled] != "true" || defaults[settings.ClientIPSource] != settings.ClientIPAuto {
		t.Fatalf("unexpected default settings: %+v", defaults)
	}
	memberRecorder := serveHandler(t, server.settings, authorizedRequest(member, "/api/settings"))
	if memberRecorder.Code != http.StatusForbidden {
		t.Fatalf("expected member settings access to be forbidden, got %d", memberRecorder.Code)
	}

	invalidSettings := []map[string]string{
		{settings.ServerURL: "ftp://short.example.com"},
		{settings.ServerURL: "https://short.example.com?token=1"},
		{settings.CacheTTLSeconds: "29"},
		{settings.CacheMaxEntries: "-1"},
		{settings.CleanupIntervalHours: "169"},
		{settings.DefaultProbeIntervalSeconds: "0"},
		{settings.ProbeTimeoutMS: "499"},
		{settings.DefaultProbeStatusCodes: "200,700"},
		{settings.DefaultCodeLength: "3"},
		{settings.PasswordMinLength: "7"},
		{settings.AccessLogEnabled: "yes"},
		{settings.AccessLogSampleRate: "101"},
		{settings.ClientIPSource: "unknown"},
		{settings.ClientIPSource: settings.ClientIPCustom},
		{settings.ClientIPHeader: "Bad Header"},
		{settings.ClientIPHeader: "X-Client-IP\r\nX-Injected: 1"},
		{settings.SessionSlidingTTL: "1"},
		{settings.StatsTopLinksLimit: "4"},
		{settings.SessionTTLHours: "721"},
		{settings.AccessRetentionDays: "0"},
		{settings.AuditRetentionDays: "3651"},
	}
	for index, payload := range invalidSettings {
		recorder := updateSettingsRequest(t, server, admin, payload)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("invalid case %d unexpectedly returned %d: %s", index, recorder.Code, recorder.Body.String())
		}
	}

	mixed := map[string]string{
		settings.CacheTTLSeconds: "120",
		settings.ProbeTimeoutMS:  "10",
	}
	if recorder := updateSettingsRequest(t, server, admin, mixed); recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected mixed valid/invalid settings to be rejected, got %d", recorder.Code)
	}
	if server.settingsSnapshot().CacheTTLSeconds != 300 {
		t.Fatal("invalid settings update partially changed cache TTL")
	}

	payload := map[string]string{
		settings.ServerURL:                   "https://short.example.com/",
		settings.CacheTTLSeconds:             "120",
		settings.CacheMaxEntries:             "3",
		settings.CleanupIntervalHours:        "12",
		settings.DefaultProbeIntervalSeconds: "45",
		settings.ProbeTimeoutMS:              "1500",
		settings.DefaultProbeStatusCodes:     "301,200,301",
		settings.DefaultCodeLength:           "9",
		settings.PasswordMinLength:           "10",
		settings.AccessLogEnabled:            "false",
		settings.AccessLogSampleRate:         "50",
		settings.ClientIPSource:              settings.ClientIPCustom,
		settings.ClientIPHeader:              "X-Client-IP",
		settings.SessionSlidingTTL:           "true",
		settings.StatsTopLinksLimit:          "5",
		settings.SessionTTLHours:             "48",
		settings.AccessRetentionDays:         "30",
		settings.AuditRetentionDays:          "180",
	}
	recorder := updateSettingsRequest(t, server, admin, payload)
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected update status %d: %s", recorder.Code, recorder.Body.String())
	}

	stored := decodeResponse[map[string]string](t, serveHandler(t, server.settings, authorizedRequest(admin, "/api/settings")))
	if stored[settings.ServerURL] != "https://short.example.com" {
		t.Fatalf("expected normalized server_url, got %q", stored[settings.ServerURL])
	}
	if stored[settings.DefaultProbeStatusCodes] != "200,301" {
		t.Fatalf("expected normalized probe status codes, got %q", stored[settings.DefaultProbeStatusCodes])
	}
	if stored[settings.ClientIPHeader] != "X-Client-IP" {
		t.Fatalf("expected client IP header, got %q", stored[settings.ClientIPHeader])
	}
	values := server.settingsSnapshot()
	if values.CacheTTLSeconds != 120 || values.CacheMaxEntries != 3 || values.ProbeTimeoutMS != 1500 {
		t.Fatalf("unexpected runtime settings snapshot: %+v", values)
	}
	if values.DefaultProbeIntervalSeconds != 45 || values.DefaultCodeLength != 9 || values.PasswordMinLength != 10 {
		t.Fatalf("unexpected runtime defaults: %+v", values)
	}
	if values.AccessLogEnabled || values.AccessLogSampleRate != 50 || values.ClientIPSource != settings.ClientIPCustom || values.ClientIPHeader != "X-Client-IP" {
		t.Fatalf("unexpected access settings: %+v", values)
	}
	if !values.SessionSlidingTTL || values.StatsTopLinksLimit != 5 || values.SessionTTLHours != 48 {
		t.Fatalf("unexpected session or stats settings: %+v", values)
	}
	if server.cache.Status().TTLSeconds != 120 || server.cache.Status().MaxEntries != 3 {
		t.Fatalf("settings were not applied to cache: %+v", server.cache.Status())
	}
	if server.resolver.Timeout() != 1500*time.Millisecond {
		t.Fatalf("settings were not applied to resolver timeout: %s", server.resolver.Timeout())
	}

	var audit model.AuditLog
	if err := server.store.DB.Where("resource_type = ?", "settings").Order("id DESC").First(&audit).Error; err != nil {
		t.Fatalf("load settings audit log: %v", err)
	}
	if !strings.Contains(audit.DetailJSON, `"cache_ttl_seconds":"120"`) {
		t.Fatalf("settings audit detail missing normalized value: %s", audit.DetailJSON)
	}
}

func TestLinkCacheTTLAndGlobalDefaults(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	mustUpdateSettings(t, server, admin, map[string]string{
		settings.ServerURL:                   "https://short.example.com/",
		settings.CacheTTLSeconds:             "120",
		settings.CacheMaxEntries:             "10",
		settings.DefaultCodeLength:           "9",
		settings.DefaultProbeIntervalSeconds: "45",
		settings.DefaultProbeStatusCodes:     "301,200",
	})

	createRecorder := linkJSONRequest(t, server, admin, http.MethodPost, "/api/links", map[string]any{
		"destination_url": "https://example.com/generated",
		"rules":           []any{},
	})
	if createRecorder.Code != http.StatusCreated {
		t.Fatalf("unexpected generated link status %d: %s", createRecorder.Code, createRecorder.Body.String())
	}
	generated := decodeResponse[linkResponse](t, createRecorder)
	if len(generated.Code) != 9 || generated.CacheTTLSeconds != 0 {
		t.Fatalf("unexpected generated link defaults: %+v", generated)
	}
	if generated.ShortURL != "https://short.example.com/"+generated.Code {
		t.Fatalf("unexpected generated short URL: %q", generated.ShortURL)
	}
	if generated.ProbeIntervalSeconds != 45 || len(generated.ProbeStatusCodes) != 0 {
		t.Fatalf("unexpected generated probe defaults: %+v", generated)
	}

	ttlRecorder := linkJSONRequest(t, server, admin, http.MethodPost, "/api/links", map[string]any{
		"code":              "ttl-demo",
		"destination_url":   "https://example.com/ttl",
		"cache_ttl_seconds": 10,
		"rules":             []any{},
	})
	if ttlRecorder.Code != http.StatusCreated {
		t.Fatalf("unexpected TTL link status %d: %s", ttlRecorder.Code, ttlRecorder.Body.String())
	}
	ttlLink := decodeResponse[linkResponse](t, ttlRecorder)
	if ttlLink.CacheTTLSeconds != 10 {
		t.Fatalf("expected per-link cache TTL 10, got %+v", ttlLink)
	}

	invalidTTL := linkJSONRequest(t, server, admin, http.MethodPost, "/api/links", map[string]any{
		"code":              "bad-ttl",
		"destination_url":   "https://example.com/bad",
		"cache_ttl_seconds": settings.MaxCacheTTLSeconds + 1,
		"rules":             []any{},
	})
	if invalidTTL.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid per-link TTL to return 400, got %d", invalidTTL.Code)
	}

	for _, code := range []string{"ttl-demo", generated.Code} {
		if recorder := executePublicPath(server, "/"+code, nil); recorder.Code != http.StatusFound {
			t.Fatalf("redirect %s returned %d: %s", code, recorder.Code, recorder.Body.String())
		}
	}
	cacheStatus := server.cache.Status()
	if cacheStatus.TTLSeconds != 120 {
		t.Fatalf("expected cache status TTL 120, got %d", cacheStatus.TTLSeconds)
	}
	foundTTLEntry := false
	for _, entry := range cacheStatus.Keys {
		if entry.Key == "link:ttl-demo" {
			foundTTLEntry = true
			if entry.TTLRemainingSeconds < 1 || entry.TTLRemainingSeconds > 10 {
				t.Fatalf("per-link cache TTL not applied: %+v", entry)
			}
		}
	}
	if !foundTTLEntry {
		t.Fatalf("expected link:ttl-demo in cache entries: %+v", cacheStatus.Keys)
	}

	mustUpdateSettings(t, server, admin, map[string]string{settings.CacheMaxEntries: "1"})
	cacheStatus = server.cache.Status()
	if cacheStatus.Entries > 1 || cacheStatus.Evictions == 0 {
		t.Fatalf("expected cache limit eviction, got %+v", cacheStatus)
	}

	var storedLink model.Link
	if err := server.store.DB.Where("code = ?", "ttl-demo").First(&storedLink).Error; err != nil {
		t.Fatalf("load stored link: %v", err)
	}
	codes := server.effectiveProbeStatusCodes(storedLink)
	if len(codes) != 2 || codes[0] != 200 || codes[1] != 301 {
		t.Fatalf("expected global probe status codes fallback, got %v", codes)
	}

	server.config.ServerURL = "https://env.example.com/"
	mustUpdateSettings(t, server, admin, map[string]string{settings.ServerURL: ""})
	listRecorder := serveHandler(t, server.listLinks, authorizedRequest(admin, "/api/links"))
	listed := decodeResponse[[]linkResponse](t, listRecorder)
	if len(listed) == 0 || !strings.HasPrefix(listed[0].ShortURL, "https://env.example.com/") {
		t.Fatalf("expected SERVER_URL fallback, got %+v", listed)
	}
}

func TestAccessLogSettingsAndClientIPSource(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	links := make([]model.Link, 0, 7)
	for index := 0; index < 7; index++ {
		links = append(links, createTestLink(t, server.store.DB, fmt.Sprintf("access-%d", index), admin.ID))
	}

	mustUpdateSettings(t, server, admin, map[string]string{settings.AccessLogEnabled: "false"})
	if recorder := executePublicPath(server, "/access-0", map[string]string{"CF-Connecting-IP": "203.0.113.9"}); recorder.Code != http.StatusFound {
		t.Fatalf("redirect with access logging disabled returned %d", recorder.Code)
	}
	var count int64
	if err := server.store.DB.Model(&model.AccessLog{}).Count(&count).Error; err != nil {
		t.Fatalf("count access logs: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no access logs when disabled, got %d", count)
	}

	mustUpdateSettings(t, server, admin, map[string]string{
		settings.AccessLogEnabled:    "true",
		settings.AccessLogSampleRate: "100",
		settings.ClientIPSource:      settings.ClientIPRemote,
	})
	executePublicPath(server, "/access-0", map[string]string{
		"CF-Connecting-IP": "203.0.113.9",
		"X-Forwarded-For":  "198.51.100.7",
	})
	var latest model.AccessLog
	if err := server.store.DB.Order("id DESC").First(&latest).Error; err != nil {
		t.Fatalf("load remote access log: %v", err)
	}
	if latest.IP != "192.0.2.1" {
		t.Fatalf("expected remote address when client_ip_source=remote, got %q", latest.IP)
	}

	mustUpdateSettings(t, server, admin, map[string]string{settings.ClientIPSource: settings.ClientIPXForwardedFor})
	executePublicPath(server, "/access-1", map[string]string{
		"CF-Connecting-IP": "203.0.113.9",
		"X-Forwarded-For":  "198.51.100.7, 10.0.0.1",
	})
	var forwarded model.AccessLog
	if err := server.store.DB.Order("id DESC").First(&forwarded).Error; err != nil {
		t.Fatalf("load forwarded access log: %v", err)
	}
	if forwarded.IP != "198.51.100.7" {
		t.Fatalf("expected X-Forwarded-For address, got %q", forwarded.IP)
	}

	mustUpdateSettings(t, server, admin, map[string]string{
		settings.ClientIPSource: settings.ClientIPCustom,
		settings.ClientIPHeader: "X-Client-IP",
	})
	executePublicPath(server, "/access-2", map[string]string{
		"CF-Connecting-IP": "203.0.113.9",
		"X-Client-IP":      "203.0.113.55, 10.0.0.1",
	})
	var custom model.AccessLog
	if err := server.store.DB.Order("id DESC").First(&custom).Error; err != nil {
		t.Fatalf("load custom header access log: %v", err)
	}
	if custom.IP != "203.0.113.55" {
		t.Fatalf("expected custom header address, got %q", custom.IP)
	}

	logs := make([]model.AccessLog, 0, 4)
	for index := 3; index < 7; index++ {
		logs = append(logs, model.AccessLog{
			LinkID: links[index].ID,
			Code:   links[index].Code,
			Status: http.StatusFound,
			IP:     fmt.Sprintf("10.0.0.%d", index+1),
		})
	}
	if err := server.store.DB.Create(&logs).Error; err != nil {
		t.Fatalf("create extra access logs: %v", err)
	}
	mustUpdateSettings(t, server, admin, map[string]string{settings.StatsTopLinksLimit: "5"})
	statsRecorder := serveHandler(t, server.stats, authorizedRequest(admin, "/api/stats"))
	if statsRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected stats status %d: %s", statsRecorder.Code, statsRecorder.Body.String())
	}
	stats := decodeResponse[statsTestResponse](t, statsRecorder)
	if len(stats.TopLinks) != 5 || stats.TotalVisits != 7 {
		t.Fatalf("unexpected limited stats response: %+v", stats)
	}
	if !shouldSampleAccess(100) || shouldSampleAccess(0) {
		t.Fatal("unexpected access sampling boundary behavior")
	}
}

func TestClientIPForSource(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.0.2.10:4321"
	request.Header.Set("CF-Connecting-IP", "203.0.113.1, 10.0.0.1")
	request.Header.Set("X-Real-IP", "203.0.113.2")
	request.Header.Set("X-Forwarded-For", "203.0.113.3, 10.0.0.2")
	request.Header.Set("X-Client-IP", "203.0.113.4, 10.0.0.3")
	for _, testCase := range []struct {
		source       string
		customHeader string
		want         string
	}{
		{source: settings.ClientIPAuto, want: "203.0.113.1"},
		{source: settings.ClientIPRemote, want: "192.0.2.10"},
		{source: settings.ClientIPCloudflare, want: "203.0.113.1"},
		{source: settings.ClientIPXRealIP, want: "203.0.113.2"},
		{source: settings.ClientIPXForwardedFor, want: "203.0.113.3"},
		{source: settings.ClientIPCustom, customHeader: "X-Client-IP", want: "203.0.113.4"},
		{source: settings.ClientIPCustom, customHeader: "X-Missing-Header", want: "192.0.2.10"},
	} {
		if got := clientIPForSource(request, testCase.source, testCase.customHeader); got != testCase.want {
			t.Fatalf("clientIPForSource(%s, %q) = %q, want %q", testCase.source, testCase.customHeader, got, testCase.want)
		}
	}
}

func TestPasswordMinLengthSetting(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	mustUpdateSettings(t, server, admin, map[string]string{settings.PasswordMinLength: "12"})

	shortPassword := strings.Repeat("a", 11)
	longPassword := strings.Repeat("a", 12)
	createRecorder := userJSONRequest(t, server, admin, http.MethodPost, "/api/users", userRequest{Username: "shortpass", Password: shortPassword})
	if createRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected short password to be rejected, got %d", createRecorder.Code)
	}
	createRecorder = userJSONRequest(t, server, admin, http.MethodPost, "/api/users", userRequest{Username: "longpass", Password: longPassword})
	if createRecorder.Code != http.StatusCreated {
		t.Fatalf("expected valid password to create user, got %d: %s", createRecorder.Code, createRecorder.Body.String())
	}
	created := decodeResponse[model.User](t, createRecorder)
	updateRecorder := userJSONRequest(t, server, admin, http.MethodPut, fmt.Sprintf("/api/users/%d", created.ID), userRequest{Password: shortPassword})
	if updateRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected short updated password to be rejected, got %d", updateRecorder.Code)
	}
}

func TestSessionSlidingTTLSetting(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	mustUpdateSettings(t, server, admin, map[string]string{
		settings.SessionTTLHours:   "24",
		settings.SessionSlidingTTL: "true",
	})

	rawToken := "sliding-session-token"
	session := model.Session{
		TokenHash: store.HashToken(rawToken),
		UserID:    admin.ID,
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := server.store.DB.Create(&session).Error; err != nil {
		t.Fatalf("create session: %v", err)
	}
	handler := server.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}))
	slidingRequest := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	slidingRequest.AddCookie(&http.Cookie{Name: "shorturl_session", Value: rawToken})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, slidingRequest)
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected sliding auth status %d: %s", recorder.Code, recorder.Body.String())
	}
	if err := server.store.DB.Where("token_hash = ?", session.TokenHash).First(&session).Error; err != nil {
		t.Fatalf("reload session: %v", err)
	}
	if session.ExpiresAt.Before(time.Now().Add(23 * time.Hour)) {
		t.Fatalf("expected session expiry to slide forward, got %s", session.ExpiresAt)
	}
	if recorder.Header().Get("Set-Cookie") == "" {
		t.Fatal("expected sliding cookie to be refreshed")
	}

	mustUpdateSettings(t, server, admin, map[string]string{settings.SessionSlidingTTL: "false"})
	if err := server.store.DB.Model(&model.Session{}).Where("token_hash = ?", session.TokenHash).Update("expires_at", time.Now().Add(time.Hour)).Error; err != nil {
		t.Fatalf("reset session expiry: %v", err)
	}
	staticRequest := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	staticRequest.AddCookie(&http.Cookie{Name: "shorturl_session", Value: rawToken})
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, staticRequest)
	if err := server.store.DB.Where("token_hash = ?", session.TokenHash).First(&session).Error; err != nil {
		t.Fatalf("reload static session: %v", err)
	}
	if session.ExpiresAt.After(time.Now().Add(2 * time.Hour)) {
		t.Fatalf("expected session expiry to remain static, got %s", session.ExpiresAt)
	}
	if recorder.Header().Get("Set-Cookie") != "" {
		t.Fatal("expected no Set-Cookie when sliding TTL is disabled")
	}
}

func updateSettingsRequest(t *testing.T, server *Server, admin model.User, values map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}
	request := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(contextWithUser(request, admin))
	recorder := httptest.NewRecorder()
	server.updateSettings(recorder, request)
	return recorder
}

func mustUpdateSettings(t *testing.T, server *Server, admin model.User, values map[string]string) {
	t.Helper()
	recorder := updateSettingsRequest(t, server, admin, values)
	if recorder.Code != http.StatusOK {
		t.Fatalf("update settings failed with %d: %s", recorder.Code, recorder.Body.String())
	}
}

func linkJSONRequest(t *testing.T, server *Server, user model.User, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	request := httptest.NewRequest(method, target, bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(contextWithUser(request, user))
	recorder := httptest.NewRecorder()
	switch method {
	case http.MethodPost:
		server.createLink(recorder, request)
	case http.MethodPut:
		server.updateLink(recorder, request)
	default:
		t.Fatalf("unsupported link method %s", method)
	}
	return recorder
}

func userJSONRequest(t *testing.T, server *Server, user model.User, method, target string, body userRequest) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal user request: %v", err)
	}
	request := httptest.NewRequest(method, target, bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(contextWithUser(request, user))
	recorder := httptest.NewRecorder()
	if method == http.MethodPost {
		server.createUser(recorder, request)
	} else {
		server.updateUser(recorder, request)
	}
	return recorder
}

func executePublicPath(server *Server, target string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, target, io.Reader(nil))
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, request)
	return recorder
}
