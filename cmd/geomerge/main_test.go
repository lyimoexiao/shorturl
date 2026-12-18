package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/lyimoexiao/shorturl/internal/geo"
	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

func writeMergeFixture(t *testing.T, databaseType string, records map[string]mmdbtype.Map) string {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType:            databaseType,
		IPVersion:               6,
		RecordSize:              28,
		IncludeReservedNetworks: true,
	})
	if err != nil {
		t.Fatalf("create fixture tree: %v", err)
	}
	for cidr, record := range records {
		_, network, parseErr := net.ParseCIDR(cidr)
		if parseErr != nil {
			t.Fatalf("parse fixture CIDR %q: %v", cidr, parseErr)
		}
		if err := tree.Insert(network, record); err != nil {
			t.Fatalf("insert fixture record %q: %v", cidr, err)
		}
	}
	path := filepath.Join(t.TempDir(), databaseType+".mmdb")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create fixture file: %v", err)
	}
	if _, err := tree.WriteTo(file); err != nil {
		file.Close()
		t.Fatalf("write fixture file: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close fixture file: %v", err)
	}
	return path
}

func TestResolveDivision(t *testing.T) {
	divisions := map[int]string{
		110000: "北京市",
		110100: "北京市",
		110105: "朝阳区",
		330000: "浙江省",
		330100: "杭州市",
		330106: "西湖区",
		410000: "河南省",
		419001: "济源市",
		710000: "台湾省",
	}
	testCases := []struct {
		name string
		code uint32
		want divisionRegion
	}{
		{
			name: "county level",
			code: 330106,
			want: divisionRegion{CountryCode: "CN", CountryName: "中国", Province: "浙江省", City: "杭州市", County: "西湖区"},
		},
		{
			name: "municipality county",
			code: 110105,
			want: divisionRegion{CountryCode: "CN", CountryName: "中国", Province: "北京市", City: "北京市", County: "朝阳区"},
		},
		{
			name: "city level",
			code: 330100,
			want: divisionRegion{CountryCode: "CN", CountryName: "中国", Province: "浙江省", City: "杭州市"},
		},
		{
			name: "province level",
			code: 330000,
			want: divisionRegion{CountryCode: "CN", CountryName: "中国", Province: "浙江省"},
		},
		{
			name: "province administered county city",
			code: 419001,
			want: divisionRegion{CountryCode: "CN", CountryName: "中国", Province: "河南省", County: "济源市"},
		},
		{
			name: "taiwan",
			code: 710000,
			want: divisionRegion{CountryCode: "TW", CountryName: "中国台湾", Province: "台湾省"},
		},
		{
			name: "unknown code",
			code: 999999,
			want: divisionRegion{},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := resolveDivision(testCase.code, divisions); got != testCase.want {
				t.Fatalf("resolveDivision(%d) = %+v, want %+v", testCase.code, got, testCase.want)
			}
		})
	}
}

func TestMergeDatabasesPrioritizesGeoCN(t *testing.T) {
	cityPath := writeMergeFixture(t, "GeoLite2-City", map[string]mmdbtype.Map{
		"203.0.113.0/24": {
			"country": mmdbtype.Map{
				"iso_code": mmdbtype.String("CN"),
				"names":    mmdbtype.Map{"zh-CN": mmdbtype.String("中国"), "en": mmdbtype.String("China")},
			},
			"subdivisions": mmdbtype.Slice{
				mmdbtype.Map{"names": mmdbtype.Map{"zh-CN": mmdbtype.String("浙江")}},
			},
			"city": mmdbtype.Map{"names": mmdbtype.Map{"zh-CN": mmdbtype.String("杭州")}},
		},
		"198.51.100.0/24": {
			"country": mmdbtype.Map{
				"iso_code": mmdbtype.String("US"),
				"names":    mmdbtype.Map{"zh-CN": mmdbtype.String("美国"), "en": mmdbtype.String("United States")},
			},
			"subdivisions": mmdbtype.Slice{
				mmdbtype.Map{"names": mmdbtype.Map{"zh-CN": mmdbtype.String("加利福尼亚州")}},
			},
			"city": mmdbtype.Map{"names": mmdbtype.Map{"zh-CN": mmdbtype.String("洛杉矶")}},
		},
	})
	cnPath := writeMergeFixture(t, "GeoCN", map[string]mmdbtype.Map{
		"203.0.113.0/25":   {"division_code": mmdbtype.Uint32(330106), "isp": mmdbtype.String("电信")},
		"203.0.113.128/25": {"division_code": mmdbtype.Uint32(330100), "isp": mmdbtype.String("联通")},
		"203.0.114.0/24":   {"division_code": mmdbtype.Uint32(110105)},
	})
	asnPath := writeMergeFixture(t, "GeoLite2-ASN", map[string]mmdbtype.Map{
		"203.0.113.0/24": {
			"autonomous_system_number":       mmdbtype.Uint32(4134),
			"autonomous_system_organization": mmdbtype.String("Chinanet"),
		},
	})
	divisionsPath := filepath.Join(t.TempDir(), "full.txt")
	divisions := "330000\t浙江省\n330100\t杭州市\n330106\t西湖区\n110000\t北京市\n110100\t北京市\n110105\t朝阳区\n"
	if err := os.WriteFile(divisionsPath, []byte(divisions), 0o644); err != nil {
		t.Fatalf("write divisions fixture: %v", err)
	}
	outputPath := filepath.Join(t.TempDir(), "merged.mmdb")
	stats, err := mergeDatabases(cityPath, asnPath, cnPath, divisionsPath, outputPath)
	if err != nil {
		t.Fatalf("merge databases: %v", err)
	}
	if stats.GeoLiteNetworks != 2 || stats.GeoCNNetworks != 3 || stats.GeoCNOverlays != 3 || stats.ASNNetworks != 1 || stats.OutputBytes <= 0 {
		t.Fatalf("unexpected merge stats: %+v", stats)
	}

	lookup, err := geo.Open(outputPath)
	if err != nil {
		t.Fatalf("open merged database: %v", err)
	}
	defer lookup.Close()
	testCases := []struct {
		ip   string
		want geo.Location
	}{
		{
			ip: "203.0.113.10",
			want: geo.Location{
				CountryCode:     "CN",
				CountryName:     "中国",
				Province:        "浙江省",
				City:            "杭州市",
				County:          "西湖区",
				ASN:             4134,
				ASNOrganization: "Chinanet",
				ISP:             "电信",
			},
		},
		{
			ip: "203.0.113.200",
			want: geo.Location{
				CountryCode:     "CN",
				CountryName:     "中国",
				Province:        "浙江省",
				City:            "杭州市",
				ASN:             4134,
				ASNOrganization: "Chinanet",
				ISP:             "联通",
			},
		},
		{
			ip:   "203.0.114.5",
			want: geo.Location{CountryCode: "CN", CountryName: "中国", Province: "北京市", City: "北京市", County: "朝阳区"},
		},
		{
			ip:   "198.51.100.5",
			want: geo.Location{CountryCode: "US", CountryName: "美国", Province: "加利福尼亚州", City: "洛杉矶"},
		},
	}
	for _, testCase := range testCases {
		if got := lookup.Lookup(testCase.ip); got != testCase.want {
			t.Fatalf("lookup %s = %+v, want %+v", testCase.ip, got, testCase.want)
		}
	}
}

func TestLoadDivisionsIgnoresMalformedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "full.txt")
	content := "330000\t浙江省\ninvalid\n330100\t \n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write divisions: %v", err)
	}
	got, err := loadDivisions(path)
	if err != nil {
		t.Fatalf("load divisions: %v", err)
	}
	if len(got) != 1 || got[330000] != "浙江省" {
		t.Fatalf("unexpected divisions: %+v", got)
	}
}
