package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/lyimoexiao/shorturl/internal/model"
)

func TestRequestDomainNormalizesForwardedHostAndPort(t *testing.T) {
	testCases := []struct {
		name    string
		target  string
		host    string
		headers map[string]string
		want    string
	}{
		{name: "plain host", target: "http://placeholder/", host: "Go.Example.COM:80", want: "go.example.com"},
		{name: "custom port", target: "http://placeholder/", host: "localhost:8080", want: "localhost:8080"},
		{name: "https default port", target: "https://placeholder/", host: "go.example.com:443", want: "go.example.com"},
		{name: "forwarded host", target: "http://placeholder/", host: "internal:8080", headers: map[string]string{
			"X-Forwarded-Host":  "Edge.Example.com:8443, internal",
			"X-Forwarded-Proto": "https",
		}, want: "edge.example.com:8443"},
		{name: "forwarded secure default port", target: "http://placeholder/", host: "internal:8080", headers: map[string]string{
			"X-Forwarded-Host":  "edge.example.com:443",
			"X-Forwarded-Proto": "https",
		}, want: "edge.example.com"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, testCase.target, nil)
			request.Host = testCase.host
			for key, value := range testCase.headers {
				request.Header.Set(key, value)
			}
			if got := requestDomain(request); got != testCase.want {
				t.Fatalf("requestDomain() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestRedirectResolvesDomainLinksAndFallsBackToGenericLinks(t *testing.T) {
	server := newTestServer(t)
	links := []model.Link{
		{Code: "shared", Domain: "", DestinationURL: "https://generic.example/", OwnerID: 1, Active: true, RulesJSON: "[]"},
		{Code: "shared", Domain: "go.example.com", DestinationURL: "https://domain.example/", OwnerID: 1, Active: true, RulesJSON: "[]"},
		{Code: "local", Domain: "localhost:8080", DestinationURL: "https://local.example/", OwnerID: 1, Active: true, RulesJSON: "[]"},
	}
	if err := server.store.DB.Create(&links).Error; err != nil {
		t.Fatalf("create links: %v", err)
	}
	handler := server.Routes()
	testCases := []struct {
		name     string
		target   string
		host     string
		wantCode int
		wantURL  string
	}{
		{name: "domain specific", target: "http://placeholder/shared", host: "go.example.com", wantCode: http.StatusFound, wantURL: "https://domain.example/"},
		{name: "generic fallback", target: "http://placeholder/shared", host: "other.example.com", wantCode: http.StatusFound, wantURL: "https://generic.example/"},
		{name: "https default port", target: "https://placeholder/shared", host: "go.example.com:443", wantCode: http.StatusFound, wantURL: "https://domain.example/"},
		{name: "custom port domain", target: "http://placeholder/local", host: "localhost:8080", wantCode: http.StatusFound, wantURL: "https://local.example/"},
		{name: "custom port mismatch", target: "http://placeholder/local", host: "localhost:9090", wantCode: http.StatusNotFound},
		{name: "missing code", target: "http://placeholder/missing", host: "go.example.com", wantCode: http.StatusNotFound},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, testCase.target, nil)
			request.Host = testCase.host
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != testCase.wantCode {
				t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
			}
			if testCase.wantURL != "" && recorder.Header().Get("Location") != testCase.wantURL {
				t.Fatalf("unexpected redirect location %q, want %q", recorder.Header().Get("Location"), testCase.wantURL)
			}
		})
	}

	var logs []model.AccessLog
	if err := server.store.DB.Order("id ASC").Find(&logs).Error; err != nil {
		t.Fatalf("load access logs: %v", err)
	}
	if len(logs) != 4 {
		t.Fatalf("expected 4 access logs for matched links, got %d", len(logs))
	}
	if logs[0].Domain != "go.example.com" || logs[1].Domain != "other.example.com" || logs[2].Domain != "go.example.com" || logs[3].Domain != "localhost:8080" {
		t.Fatalf("unexpected access log domains: %+v", logs)
	}
}

func TestGenericLinkCacheInvalidationAppliesToDomainFallback(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")

	createRequest := httptest.NewRequest(http.MethodPost, "/api/links", strings.NewReader(`{"code":"alias","destination_url":"https://example.com/first","rules":[]}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest = createRequest.WithContext(contextWithUser(createRequest, admin))
	createRecorder := serveHandler(t, server.createLink, createRequest)
	if createRecorder.Code != http.StatusCreated {
		t.Fatalf("unexpected create status %d: %s", createRecorder.Code, createRecorder.Body.String())
	}
	var created linkResponse
	if err := json.Unmarshal(createRecorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}

	handler := server.Routes()
	firstRequest := httptest.NewRequest(http.MethodGet, "http://placeholder/alias", nil)
	firstRequest.Host = "fallback.example.com"
	firstRecorder := httptest.NewRecorder()
	handler.ServeHTTP(firstRecorder, firstRequest)
	if firstRecorder.Code != http.StatusFound || firstRecorder.Header().Get("Location") != "https://example.com/first" {
		t.Fatalf("unexpected first redirect %d %q", firstRecorder.Code, firstRecorder.Header().Get("Location"))
	}

	updateRequest := httptest.NewRequest(http.MethodPut, "/api/links/"+strconv.FormatUint(uint64(created.ID), 10), strings.NewReader(`{"code":"alias","destination_url":"https://example.com/second","routing_mode":"single","rules":[]}`))
	updateRequest.Header.Set("Content-Type", "application/json")
	updateRequest = updateRequest.WithContext(contextWithUser(updateRequest, admin))
	updateRequest = withChiURLParam(updateRequest, "id", strconv.FormatUint(uint64(created.ID), 10))
	updateRecorder := serveHandler(t, server.updateLink, updateRequest)
	if updateRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected update status %d: %s", updateRecorder.Code, updateRecorder.Body.String())
	}

	secondRequest := httptest.NewRequest(http.MethodGet, "http://placeholder/alias", nil)
	secondRequest.Host = "fallback.example.com"
	secondRecorder := httptest.NewRecorder()
	handler.ServeHTTP(secondRecorder, secondRequest)
	if secondRecorder.Code != http.StatusFound || secondRecorder.Header().Get("Location") != "https://example.com/second" {
		t.Fatalf("stale domain fallback cache returned %d %q", secondRecorder.Code, secondRecorder.Header().Get("Location"))
	}
}

func TestHomePageDoesNotRedirectToAdmin(t *testing.T) {
	server := newTestServer(t)
	request := httptest.NewRequest(http.MethodGet, "http://short.example.com/", nil)
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected home page without plugins to return 404, got %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	if recorder.Header().Get("Location") != "" {
		t.Fatal("home page must not redirect to /admin/")
	}
}

func TestDomainLinkShortURLUsesBoundDomainAndRequestScheme(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	body := `{"code":"domain-short","domain":"go.example.com","destination_url":"https://example.com/target","rules":[]}`
	request := httptest.NewRequest(http.MethodPost, "https://admin.example.com/api/links", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(contextWithUser(request, admin))
	recorder := serveHandler(t, server.createLink, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("unexpected create status %d: %s", recorder.Code, recorder.Body.String())
	}
	var created linkResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Domain != "go.example.com" || created.ShortURL != "https://go.example.com/domain-short" {
		t.Fatalf("unexpected domain link response: %+v", created)
	}
}

func TestCreateInactiveLinkPersistsDisabledState(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	body := `{"code":"disabled-new","destination_url":"https://example.com/disabled","active":false,"rules":[]}`
	request := httptest.NewRequest(http.MethodPost, "/api/links", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(contextWithUser(request, admin))
	recorder := serveHandler(t, server.createLink, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("unexpected create status %d: %s", recorder.Code, recorder.Body.String())
	}
	var created linkResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Active {
		t.Fatalf("expected inactive link to stay disabled: %+v", created)
	}
	redirectRequest := httptest.NewRequest(http.MethodGet, "http://placeholder/disabled-new", nil)
	redirectRecorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(redirectRecorder, redirectRequest)
	if redirectRecorder.Code != http.StatusForbidden {
		t.Fatalf("expected disabled link to return 403, got %d %q", redirectRecorder.Code, redirectRecorder.Header().Get("Location"))
	}
}

func TestDomainSpecificLinkOverridesWarmGenericFallbackCache(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	generic := model.Link{Code: "shared", Domain: "", DestinationURL: "https://generic.example/", OwnerID: admin.ID, Active: true, RulesJSON: "[]"}
	if err := server.store.DB.Create(&generic).Error; err != nil {
		t.Fatalf("create generic link: %v", err)
	}
	handler := server.Routes()
	redirect := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "http://placeholder/shared", nil)
		request.Host = "go.example.com"
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	if recorder := redirect(); recorder.Code != http.StatusFound || recorder.Header().Get("Location") != "https://generic.example/" {
		t.Fatalf("unexpected generic fallback %d %q", recorder.Code, recorder.Header().Get("Location"))
	}

	createRequest := httptest.NewRequest(http.MethodPost, "/api/links", strings.NewReader(`{"code":"shared","domain":"go.example.com","destination_url":"https://specific.example/","rules":[]}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest = createRequest.WithContext(contextWithUser(createRequest, admin))
	createRecorder := serveHandler(t, server.createLink, createRequest)
	if createRecorder.Code != http.StatusCreated {
		t.Fatalf("unexpected create status %d: %s", createRecorder.Code, createRecorder.Body.String())
	}
	var created linkResponse
	if err := json.Unmarshal(createRecorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if recorder := redirect(); recorder.Code != http.StatusFound || recorder.Header().Get("Location") != "https://specific.example/" {
		t.Fatalf("domain-specific link was shadowed by cached fallback: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}

	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/links/"+strconv.FormatUint(uint64(created.ID), 10), nil)
	deleteRequest = deleteRequest.WithContext(contextWithUser(deleteRequest, admin))
	deleteRequest = withChiURLParam(deleteRequest, "id", strconv.FormatUint(uint64(created.ID), 10))
	deleteRecorder := serveHandler(t, server.deleteLink, deleteRequest)
	if deleteRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected delete status %d: %s", deleteRecorder.Code, deleteRecorder.Body.String())
	}
	if recorder := redirect(); recorder.Code != http.StatusFound || recorder.Header().Get("Location") != "https://generic.example/" {
		t.Fatalf("generic fallback was not restored after deleting domain link: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
}

func withChiURLParam(request *http.Request, key, value string) *http.Request {
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add(key, value)
	return request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
}
