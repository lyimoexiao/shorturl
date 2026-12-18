package httpapi

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicBaseURL(t *testing.T) {
	testCases := []struct {
		name       string
		configured string
		host       string
		tls        bool
		headers    map[string]string
		want       string
	}{
		{
			name:       "configured override",
			configured: "https://short.example.com/",
			host:       "internal:8080",
			want:       "https://short.example.com",
		},
		{
			name: "request host",
			host: "192.168.1.20:8080",
			want: "http://192.168.1.20:8080",
		},
		{
			name: "tls request",
			host: "short.example.com",
			tls:  true,
			want: "https://short.example.com",
		},
		{
			name: "forwarded headers",
			host: "127.0.0.1:8080",
			headers: map[string]string{
				"X-Forwarded-Host":  "edge.example.com, internal",
				"X-Forwarded-Proto": "https, http",
			},
			want: "https://edge.example.com",
		},
		{
			name:    "forwarded host keeps port",
			host:    "127.0.0.1:8080",
			headers: map[string]string{"X-Forwarded-Host": "edge.example.com:8443"},
			want:    "http://edge.example.com:8443",
		},
		{
			name: "missing host",
			want: "",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "http://placeholder/api/links", nil)
			request.Host = testCase.host
			if testCase.tls {
				request.TLS = &tls.ConnectionState{}
			}
			for key, value := range testCase.headers {
				request.Header.Set(key, value)
			}
			if got := publicBaseURL(request, testCase.configured); got != testCase.want {
				t.Fatalf("publicBaseURL() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestLinkResponsesResolvePublicBaseURL(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")

	createRequest := httptest.NewRequest(http.MethodPost, "/api/links", strings.NewReader(`{"code":"host-check","destination_url":"https://example.com","rules":[]}`))
	createRequest.Host = "short.local:9090"
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest = createRequest.WithContext(contextWithUser(createRequest, admin))
	createRecorder := httptest.NewRecorder()
	server.createLink(createRecorder, createRequest)
	if createRecorder.Code != http.StatusCreated {
		t.Fatalf("unexpected create status %d: %s", createRecorder.Code, createRecorder.Body.String())
	}
	var created linkResponse
	if err := json.Unmarshal(createRecorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.ShortURL != "http://short.local:9090/host-check" {
		t.Fatalf("unexpected created short url: %q", created.ShortURL)
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/api/links", nil)
	listRequest.Host = "short.local:9090"
	listRequest = listRequest.WithContext(contextWithUser(listRequest, admin))
	listRecorder := httptest.NewRecorder()
	server.listLinks(listRecorder, listRequest)
	if listRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected list status %d: %s", listRecorder.Code, listRecorder.Body.String())
	}
	var listed []linkResponse
	if err := json.Unmarshal(listRecorder.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listed) != 1 || listed[0].ShortURL != "http://short.local:9090/host-check" {
		t.Fatalf("unexpected listed short url: %+v", listed)
	}

	server.config.ServerURL = "https://short.example.com/"
	overrideRequest := httptest.NewRequest(http.MethodGet, "/api/links", nil)
	overrideRequest.Host = "internal:8080"
	overrideRequest = overrideRequest.WithContext(contextWithUser(overrideRequest, admin))
	overrideRecorder := httptest.NewRecorder()
	server.listLinks(overrideRecorder, overrideRequest)
	var overridden []linkResponse
	if err := json.Unmarshal(overrideRecorder.Body.Bytes(), &overridden); err != nil {
		t.Fatalf("decode override response: %v", err)
	}
	if len(overridden) != 1 || overridden[0].ShortURL != "https://short.example.com/host-check" {
		t.Fatalf("expected configured SERVER_URL override, got %+v", overridden)
	}
}
