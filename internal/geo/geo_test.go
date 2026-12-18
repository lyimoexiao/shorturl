package geo

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

func writeTestDB(t *testing.T, databaseType string, records map[string]mmdbtype.Map) string {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType:            databaseType,
		IPVersion:               6,
		RecordSize:              28,
		IncludeReservedNetworks: true,
	})
	if err != nil {
		t.Fatalf("create test mmdb: %v", err)
	}
	for cidr, record := range records {
		_, network, parseErr := net.ParseCIDR(cidr)
		if parseErr != nil {
			t.Fatalf("parse test CIDR %q: %v", cidr, parseErr)
		}
		if err := tree.Insert(network, record); err != nil {
			t.Fatalf("insert test record %q: %v", cidr, err)
		}
	}
	path := filepath.Join(t.TempDir(), "geo.mmdb")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create test mmdb file: %v", err)
	}
	if _, err := tree.WriteTo(file); err != nil {
		file.Close()
		t.Fatalf("write test mmdb: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close test mmdb: %v", err)
	}
	return path
}

func TestMergedDatabaseLookup(t *testing.T) {
	path := writeTestDB(t, mergedDatabaseType, map[string]mmdbtype.Map{
		"203.0.113.0/24": {
			"country_code":     mmdbtype.String("cn"),
			"country_name":     mmdbtype.String("中国"),
			"province":         mmdbtype.String("浙江省"),
			"city":             mmdbtype.String("杭州市"),
			"county":           mmdbtype.String("西湖区"),
			"asn":              mmdbtype.Uint32(4134),
			"asn_organization": mmdbtype.String("Chinanet"),
			"isp":              mmdbtype.String("电信"),
		},
	})
	lookup, err := Open(path)
	if err != nil {
		t.Fatalf("open merged database: %v", err)
	}
	defer lookup.Close()

	got := lookup.Lookup("203.0.113.10")
	want := Location{
		CountryCode:     "CN",
		CountryName:     "中国",
		Province:        "浙江省",
		City:            "杭州市",
		County:          "西湖区",
		ASN:             4134,
		ASNOrganization: "Chinanet",
		ISP:             "电信",
	}
	if got != want {
		t.Fatalf("merged lookup = %+v, want %+v", got, want)
	}
	if got := lookup.Lookup("not-an-ip"); got != (Location{}) {
		t.Fatalf("invalid IP lookup = %+v, want empty", got)
	}
	var nilLookup *Lookup
	if got := nilLookup.Lookup("203.0.113.10"); got != (Location{}) {
		t.Fatalf("nil lookup = %+v, want empty", got)
	}
}

func TestLegacyASNLookup(t *testing.T) {
	path := writeTestDB(t, "GeoLite2-ASN", map[string]mmdbtype.Map{
		"8.8.8.0/24": {
			"autonomous_system_number":       mmdbtype.Uint32(15169),
			"autonomous_system_organization": mmdbtype.String("Google LLC"),
		},
	})
	lookup, err := Open(path)
	if err != nil {
		t.Fatalf("open legacy ASN database: %v", err)
	}
	defer lookup.Close()

	got := lookup.Lookup("8.8.8.8")
	want := Location{
		ASN:             15169,
		ASNOrganization: "Google LLC",
	}
	if got != want {
		t.Fatalf("legacy ASN lookup = %+v, want %+v", got, want)
	}
}

func TestLegacyGeoLiteCityLookup(t *testing.T) {
	path := writeTestDB(t, "GeoLite2-City", map[string]mmdbtype.Map{
		"198.51.100.0/24": {
			"country": mmdbtype.Map{
				"iso_code": mmdbtype.String("us"),
				"names": mmdbtype.Map{
					"en": mmdbtype.String("United States"),
				},
			},
			"subdivisions": mmdbtype.Slice{
				mmdbtype.Map{"names": mmdbtype.Map{"en": mmdbtype.String("California")}},
				mmdbtype.Map{"names": mmdbtype.Map{"zh-CN": mmdbtype.String("洛杉矶县"), "en": mmdbtype.String("Los Angeles County")}},
			},
			"city": mmdbtype.Map{
				"names": mmdbtype.Map{
					"zh-CN": mmdbtype.String("洛杉矶"),
					"en":    mmdbtype.String("Los Angeles"),
				},
			},
		},
		"192.0.2.0/24": {
			"registered_country": mmdbtype.Map{
				"iso_code": mmdbtype.String("jp"),
				"names":    mmdbtype.Map{"en": mmdbtype.String("Japan")},
			},
		},
	})
	lookup, err := Open(path)
	if err != nil {
		t.Fatalf("open legacy city database: %v", err)
	}
	defer lookup.Close()

	got := lookup.Lookup("198.51.100.20")
	want := Location{
		CountryCode: "US",
		CountryName: "United States",
		Province:    "California",
		City:        "洛杉矶",
		County:      "洛杉矶县",
	}
	if got != want {
		t.Fatalf("legacy city lookup = %+v, want %+v", got, want)
	}
	fallback := lookup.Lookup("192.0.2.10")
	if fallback.CountryCode != "JP" || fallback.CountryName != "Japan" {
		t.Fatalf("registered country fallback = %+v", fallback)
	}
	if got := lookup.Country("198.51.100.20"); got != "US" {
		t.Fatalf("Country() = %q, want US", got)
	}
}

func TestOpenInvalidDatabase(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing.mmdb")); err == nil {
		t.Fatal("expected Open to fail for missing database")
	}
}
