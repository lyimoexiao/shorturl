package httpapi

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lyimoexiao/shorturl/internal/geo"
	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

func writeGeoLookupFixture(t *testing.T) string {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType:            "ShortURL-GeoIP",
		IPVersion:               6,
		RecordSize:              28,
		IncludeReservedNetworks: true,
	})
	if err != nil {
		t.Fatalf("create geo lookup fixture: %v", err)
	}
	_, network, err := net.ParseCIDR("203.0.113.0/24")
	if err != nil {
		t.Fatalf("parse fixture CIDR: %v", err)
	}
	if err := tree.Insert(network, mmdbtype.Map{
		"country_code":     mmdbtype.String("CN"),
		"country_name":     mmdbtype.String("中国"),
		"province":         mmdbtype.String("浙江省"),
		"city":             mmdbtype.String("杭州市"),
		"county":           mmdbtype.String("西湖区"),
		"asn":              mmdbtype.Uint32(4134),
		"asn_organization": mmdbtype.String("Chinanet"),
		"isp":              mmdbtype.String("电信"),
	}); err != nil {
		t.Fatalf("insert geo lookup fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "geo.mmdb")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create geo lookup fixture file: %v", err)
	}
	if _, err := tree.WriteTo(file); err != nil {
		file.Close()
		t.Fatalf("write geo lookup fixture: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close geo lookup fixture: %v", err)
	}
	return path
}

func TestGeoLookup(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	lookup, err := geo.Open(writeGeoLookupFixture(t))
	if err != nil {
		t.Fatalf("open geo lookup fixture: %v", err)
	}
	defer lookup.Close()
	server.SetGeo(lookup)

	recorder := serveHandler(t, server.geoLookup, authorizedRequest(admin, "/api/geo/lookup?ip=203.0.113.10"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected geo lookup status %d: %s", recorder.Code, recorder.Body.String())
	}
	result := decodeResponse[geoLookupResponse](t, recorder)
	if result.IP != "203.0.113.10" || result.CountryCode != "CN" || result.CountryName != "中国" ||
		result.Province != "浙江省" || result.City != "杭州市" || result.County != "西湖区" ||
		result.ASN != 4134 || result.ASNOrganization != "Chinanet" || result.ISP != "电信" {
		t.Fatalf("unexpected geo lookup response: %+v", result)
	}

	privateRecorder := serveHandler(t, server.geoLookup, authorizedRequest(admin, "/api/geo/lookup?ip=10.0.0.1"))
	if privateRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected private IP lookup status %d: %s", privateRecorder.Code, privateRecorder.Body.String())
	}
	privateResult := decodeResponse[geoLookupResponse](t, privateRecorder)
	if privateResult.IP != "10.0.0.1" || privateResult != (geoLookupResponse{IP: "10.0.0.1"}) {
		t.Fatalf("unexpected private IP lookup response: %+v", privateResult)
	}
}

func TestGeoLookupRequiresAuthentication(t *testing.T) {
	server := newTestServer(t)
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/geo/lookup?ip=203.0.113.10", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated geo lookup, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestGeoLookupValidationAndUnavailable(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")

	for _, testCase := range []struct {
		name   string
		target string
	}{
		{name: "missing ip", target: "/api/geo/lookup"},
		{name: "empty ip", target: "/api/geo/lookup?ip="},
		{name: "blank ip", target: "/api/geo/lookup?ip=%20%20"},
		{name: "duplicate ip", target: "/api/geo/lookup?ip=1.1.1.1&ip=8.8.8.8"},
		{name: "invalid ip", target: "/api/geo/lookup?ip=not-an-ip"},
		{name: "long ip", target: "/api/geo/lookup?" + url.Values{"ip": {strings.Repeat("1", maxLogIPFilterLength+1)}}.Encode()},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := serveHandler(t, server.geoLookup, authorizedRequest(admin, testCase.target))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}

	unavailableRecorder := serveHandler(t, server.geoLookup, authorizedRequest(admin, "/api/geo/lookup?ip=8.8.8.8"))
	if unavailableRecorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without geoip, got %d: %s", unavailableRecorder.Code, unavailableRecorder.Body.String())
	}
}
