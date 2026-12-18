package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/inserter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
	"github.com/oschwald/maxminddb-golang"
)

const (
	defaultGeoLiteCityURL = "https://github.com/P3TERX/GeoLite.mmdb/releases/download/2026.12.16/GeoLite2-City.mmdb"
	defaultGeoLiteASNURL  = "https://github.com/P3TERX/GeoLite.mmdb/releases/download/2026.12.16/GeoLite2-ASN.mmdb"
	defaultGeoCNURL       = "https://github.com/ljxi/GeoCN/releases/download/v26.4.19/GeoCN.mmdb"
	defaultDivisionsURL   = "https://raw.githubusercontent.com/ljxi/GeoCN/v26.4.19/data/full.txt"
)

var defaultChecksums = map[string]string{
	defaultGeoLiteCityURL: "d9255ecc72a1b13d0f0f416e15ce3c8b82207cfdb5a3d8ae81aa0fa1af22f02a",
	defaultGeoLiteASNURL:  "f539e23a2dfedeecfafe85b188fe22e647352dd3760f469d709f3ce2e7f2ea8e",
	defaultGeoCNURL:       "9d81ae1a050ab53011821739654735c2f6dd49a91903ba2ceacc30af58df3682",
	defaultDivisionsURL:   "ece4ad267de9b21a28349336a8b5121618bc74dbea9aee3362c95550c2150f1a",
}

type options struct {
	output       string
	cityPath     string
	cityURL      string
	citySHA256   string
	asnPath      string
	asnURL       string
	asnSHA256    string
	geoCNPath    string
	geoCNURL     string
	geoCNSHA256  string
	divisions    string
	divisionsURL string
	divisionsSHA string
	workDir      string
}

type mergeStats struct {
	GeoLiteNetworks int
	GeoCNNetworks   int
	GeoCNOverlays   int
	ASNNetworks     int
	OutputBytes     int64
}

type names struct {
	ZhCN string `maxminddb:"zh-CN"`
	En   string `maxminddb:"en"`
}

func pickName(value names) string {
	if name := strings.TrimSpace(value.ZhCN); name != "" {
		return name
	}
	return strings.TrimSpace(value.En)
}

func main() {
	log.SetFlags(0)

	var opts options
	flag.StringVar(&opts.output, "out", filepath.Join("data", "shorturl-geo.mmdb"), "path to write the merged MMDB")
	flag.StringVar(&opts.cityPath, "city", "", "local GeoLite2-City.mmdb path (overrides -city-url)")
	flag.StringVar(&opts.cityURL, "city-url", defaultGeoLiteCityURL, "GeoLite2-City.mmdb download URL")
	flag.StringVar(&opts.citySHA256, "city-sha256", "", "expected SHA-256 of GeoLite2-City.mmdb")
	flag.StringVar(&opts.asnPath, "asn", "", "local GeoLite2-ASN.mmdb path (overrides -asn-url)")
	flag.StringVar(&opts.asnURL, "asn-url", defaultGeoLiteASNURL, "GeoLite2-ASN.mmdb download URL")
	flag.StringVar(&opts.asnSHA256, "asn-sha256", "", "expected SHA-256 of GeoLite2-ASN.mmdb")
	flag.StringVar(&opts.geoCNPath, "cn", "", "local GeoCN.mmdb path (overrides -cn-url)")
	flag.StringVar(&opts.geoCNURL, "cn-url", defaultGeoCNURL, "GeoCN.mmdb download URL")
	flag.StringVar(&opts.geoCNSHA256, "cn-sha256", "", "expected SHA-256 of GeoCN.mmdb")
	flag.StringVar(&opts.divisions, "divisions", "", "local GeoCN full.txt path (overrides -divisions-url)")
	flag.StringVar(&opts.divisionsURL, "divisions-url", defaultDivisionsURL, "GeoCN division mapping URL")
	flag.StringVar(&opts.divisionsSHA, "divisions-sha256", "", "expected SHA-256 of the division mapping")
	flag.StringVar(&opts.workDir, "work-dir", "", "directory for temporary downloads (defaults to a system temp directory)")
	flag.Parse()

	stats, err := run(opts)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf(
		"merged geo database written to %s: geolite=%d geocn=%d overlays=%d asn=%d bytes=%d",
		opts.output,
		stats.GeoLiteNetworks,
		stats.GeoCNNetworks,
		stats.GeoCNOverlays,
		stats.ASNNetworks,
		stats.OutputBytes,
	)
}

func run(opts options) (mergeStats, error) {
	if strings.TrimSpace(opts.output) == "" {
		return mergeStats{}, fmt.Errorf("output path is required")
	}
	tempDir := ""
	if opts.workDir == "" {
		dir, err := os.MkdirTemp("", "shorturl-geomerge-*")
		if err != nil {
			return mergeStats{}, fmt.Errorf("create temporary directory: %w", err)
		}
		tempDir = dir
		defer os.RemoveAll(tempDir)
	} else {
		if err := os.MkdirAll(opts.workDir, 0o755); err != nil {
			return mergeStats{}, fmt.Errorf("create work directory: %w", err)
		}
		tempDir = opts.workDir
	}

	cityPath, err := resolveSource("GeoLite2-City.mmdb", opts.cityPath, opts.cityURL, opts.citySHA256, tempDir)
	if err != nil {
		return mergeStats{}, err
	}
	asnPath, err := resolveSource("GeoLite2-ASN.mmdb", opts.asnPath, opts.asnURL, opts.asnSHA256, tempDir)
	if err != nil {
		return mergeStats{}, err
	}
	cnPath, err := resolveSource("GeoCN.mmdb", opts.geoCNPath, opts.geoCNURL, opts.geoCNSHA256, tempDir)
	if err != nil {
		return mergeStats{}, err
	}
	divisionsPath, err := resolveSource("full.txt", opts.divisions, opts.divisionsURL, opts.divisionsSHA, tempDir)
	if err != nil {
		return mergeStats{}, err
	}
	return mergeDatabases(cityPath, asnPath, cnPath, divisionsPath, opts.output)
}

func resolveSource(name, localPath, sourceURL, expectedSHA, tempDir string) (string, error) {
	if localPath != "" {
		if expectedSHA != "" {
			if err := verifyFileSHA256(localPath, expectedSHA); err != nil {
				return "", fmt.Errorf("%s: %w", name, err)
			}
		}
		return localPath, nil
	}
	if strings.TrimSpace(sourceURL) == "" {
		return "", fmt.Errorf("%s path or URL is required", name)
	}
	if expectedSHA == "" {
		expectedSHA = defaultChecksums[sourceURL]
	}
	target := filepath.Join(tempDir, name)
	if err := downloadFile(sourceURL, target, expectedSHA); err != nil {
		return "", fmt.Errorf("download %s: %w", name, err)
	}
	return target, nil
}

func downloadFile(sourceURL, target, expectedSHA string) error {
	client := &http.Client{Timeout: 10 * time.Minute}
	response, err := client.Get(sourceURL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", response.Status)
	}
	file, err := os.Create(target)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hasher), response.Body)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA != "" && !strings.EqualFold(actualSHA, expectedSHA) {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", expectedSHA, actualSHA)
	}
	log.Printf("downloaded %s (%d bytes, sha256=%s)", sourceURL, size, actualSHA)
	return nil
}

func verifyFileSHA256(path, expected string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return err
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", expected, actual)
	}
	return nil
}

func loadDivisions(path string) (map[int]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open divisions: %w", err)
	}
	defer file.Close()
	divisions := make(map[int]string, 4096)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		parts := strings.SplitN(scanner.Text(), "\t", 2)
		if len(parts) != 2 {
			continue
		}
		code, parseErr := strconv.Atoi(strings.TrimSpace(parts[0]))
		if parseErr != nil {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name != "" {
			divisions[code] = name
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read divisions: %w", err)
	}
	return divisions, nil
}

type divisionRegion struct {
	CountryCode string
	CountryName string
	Province    string
	City        string
	County      string
}

func resolveDivision(code uint32, divisions map[int]string) divisionRegion {
	numeric := int(code)
	if numeric <= 0 {
		return divisionRegion{}
	}
	provinceCode := (numeric / 10000) * 10000
	cityCode := (numeric / 100) * 100
	region := divisionRegion{
		Province: divisions[provinceCode],
	}
	if cityCode != provinceCode {
		region.City = divisions[cityCode]
	}
	if numeric != cityCode && numeric != provinceCode {
		region.County = divisions[numeric]
	}
	if region.Province == "" && region.City == "" && region.County == "" {
		return divisionRegion{}
	}
	switch provinceCode / 10000 {
	case 71:
		region.CountryCode, region.CountryName = "TW", "中国台湾"
	case 81:
		region.CountryCode, region.CountryName = "HK", "中国香港"
	case 82:
		region.CountryCode, region.CountryName = "MO", "中国澳门"
	default:
		region.CountryCode, region.CountryName = "CN", "中国"
	}
	return region
}

type geoRecord struct {
	CountryCode string
	CountryName string
	Province    string
	City        string
	County      string
	ISP         string
}

func (r geoRecord) mmdbMap() mmdbtype.Map {
	record := mmdbtype.Map{}
	if r.CountryCode != "" {
		record["country_code"] = mmdbtype.String(r.CountryCode)
	}
	if r.CountryName != "" {
		record["country_name"] = mmdbtype.String(r.CountryName)
	}
	if r.Province != "" {
		record["province"] = mmdbtype.String(r.Province)
	}
	if r.City != "" {
		record["city"] = mmdbtype.String(r.City)
	}
	if r.County != "" {
		record["county"] = mmdbtype.String(r.County)
	}
	if r.ISP != "" {
		record["isp"] = mmdbtype.String(r.ISP)
	}
	return record
}

func (r geoRecord) empty() bool {
	return r.CountryCode == "" && r.CountryName == "" && r.Province == "" && r.City == "" && r.County == "" && r.ISP == ""
}

func mergeDatabases(cityPath, asnPath, cnPath, divisionsPath, outputPath string) (mergeStats, error) {
	started := time.Now()
	divisions, err := loadDivisions(divisionsPath)
	if err != nil {
		return mergeStats{}, err
	}

	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType:            "ShortURL-GeoIP",
		Description:             map[string]string{"en": "ShortURL merged GeoIP (GeoLite2-City + GeoCN + GeoLite2-ASN)"},
		Languages:               []string{"zh-CN", "en"},
		RecordSize:              28,
		IPVersion:               6,
		IncludeReservedNetworks: true,
	})
	if err != nil {
		return mergeStats{}, fmt.Errorf("create mmdb tree: %w", err)
	}

	cityDB, err := maxminddb.Open(cityPath)
	if err != nil {
		return mergeStats{}, fmt.Errorf("open GeoLite2 city database: %w", err)
	}
	stats := mergeStats{}
	cityNetworks := cityDB.Networks(maxminddb.SkipAliasedNetworks)
	for cityNetworks.Next() {
		var record struct {
			Country struct {
				ISOCode string `maxminddb:"iso_code"`
				Names   names  `maxminddb:"names"`
			} `maxminddb:"country"`
			RegisteredCountry struct {
				ISOCode string `maxminddb:"iso_code"`
				Names   names  `maxminddb:"names"`
			} `maxminddb:"registered_country"`
			Subdivisions []struct {
				Names names `maxminddb:"names"`
			} `maxminddb:"subdivisions"`
			City struct {
				Names names `maxminddb:"names"`
			} `maxminddb:"city"`
		}
		network, decodeErr := cityNetworks.Network(&record)
		if decodeErr != nil {
			cityDB.Close()
			return mergeStats{}, fmt.Errorf("decode GeoLite2 network: %w", decodeErr)
		}
		stats.GeoLiteNetworks++
		countryCode := strings.ToUpper(strings.TrimSpace(record.Country.ISOCode))
		countryName := pickName(record.Country.Names)
		if countryCode == "" {
			countryCode = strings.ToUpper(strings.TrimSpace(record.RegisteredCountry.ISOCode))
		}
		if countryName == "" {
			countryName = pickName(record.RegisteredCountry.Names)
		}
		entry := geoRecord{
			CountryCode: countryCode,
			CountryName: countryName,
			City:        pickName(record.City.Names),
		}
		if len(record.Subdivisions) > 0 {
			entry.Province = pickName(record.Subdivisions[0].Names)
		}
		if len(record.Subdivisions) > 1 {
			entry.County = pickName(record.Subdivisions[1].Names)
		}
		if entry.empty() {
			continue
		}
		if err := tree.Insert(network, entry.mmdbMap()); err != nil {
			cityDB.Close()
			return mergeStats{}, fmt.Errorf("insert GeoLite2 network %s: %w", network, err)
		}
		if stats.GeoLiteNetworks%1_000_000 == 0 {
			log.Printf("inserted %d GeoLite2 networks in %s", stats.GeoLiteNetworks, time.Since(started).Round(time.Second))
		}
	}
	if err := cityNetworks.Err(); err != nil {
		cityDB.Close()
		return mergeStats{}, fmt.Errorf("iterate GeoLite2 networks: %w", err)
	}
	if err := cityDB.Close(); err != nil {
		return mergeStats{}, fmt.Errorf("close GeoLite2 database: %w", err)
	}

	geoCN, err := maxminddb.Open(cnPath)
	if err != nil {
		return mergeStats{}, fmt.Errorf("open GeoCN database: %w", err)
	}
	cnNetworks := geoCN.Networks(maxminddb.SkipAliasedNetworks)
	for cnNetworks.Next() {
		var record struct {
			DivisionCode uint32 `maxminddb:"division_code"`
			ISP          string `maxminddb:"isp"`
		}
		network, decodeErr := cnNetworks.Network(&record)
		if decodeErr != nil {
			geoCN.Close()
			return mergeStats{}, fmt.Errorf("decode GeoCN network: %w", decodeErr)
		}
		stats.GeoCNNetworks++
		region := resolveDivision(record.DivisionCode, divisions)
		if region.CountryCode == "" {
			continue
		}
		entry := geoRecord{
			CountryCode: region.CountryCode,
			CountryName: region.CountryName,
			Province:    region.Province,
			City:        region.City,
			County:      region.County,
			ISP:         strings.TrimSpace(record.ISP),
		}
		if err := tree.Insert(network, entry.mmdbMap()); err != nil {
			geoCN.Close()
			return mergeStats{}, fmt.Errorf("insert GeoCN network %s: %w", network, err)
		}
		stats.GeoCNOverlays++
	}
	if err := cnNetworks.Err(); err != nil {
		geoCN.Close()
		return mergeStats{}, fmt.Errorf("iterate GeoCN networks: %w", err)
	}
	if err := geoCN.Close(); err != nil {
		return mergeStats{}, fmt.Errorf("close GeoCN database: %w", err)
	}

	asnDB, err := maxminddb.Open(asnPath)
	if err != nil {
		return mergeStats{}, fmt.Errorf("open GeoLite2 ASN database: %w", err)
	}
	asnNetworks := asnDB.Networks(maxminddb.SkipAliasedNetworks)
	for asnNetworks.Next() {
		var record struct {
			Number       uint32 `maxminddb:"autonomous_system_number"`
			Organization string `maxminddb:"autonomous_system_organization"`
		}
		network, decodeErr := asnNetworks.Network(&record)
		if decodeErr != nil {
			asnDB.Close()
			return mergeStats{}, fmt.Errorf("decode GeoLite2 ASN network: %w", decodeErr)
		}
		entry := mmdbtype.Map{}
		if record.Number != 0 {
			entry["asn"] = mmdbtype.Uint32(record.Number)
		}
		if organization := strings.TrimSpace(record.Organization); organization != "" {
			entry["asn_organization"] = mmdbtype.String(organization)
		}
		if len(entry) == 0 {
			continue
		}
		if err := tree.InsertFunc(network, inserter.TopLevelMergeWith(entry)); err != nil {
			asnDB.Close()
			return mergeStats{}, fmt.Errorf("merge GeoLite2 ASN network %s: %w", network, err)
		}
		stats.ASNNetworks++
	}
	if err := asnNetworks.Err(); err != nil {
		asnDB.Close()
		return mergeStats{}, fmt.Errorf("iterate GeoLite2 ASN networks: %w", err)
	}
	if err := asnDB.Close(); err != nil {
		return mergeStats{}, fmt.Errorf("close GeoLite2 ASN database: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return mergeStats{}, fmt.Errorf("create output directory: %w", err)
	}
	tempOutput := outputPath + ".tmp"
	output, err := os.Create(tempOutput)
	if err != nil {
		return mergeStats{}, fmt.Errorf("create output file: %w", err)
	}
	written, writeErr := tree.WriteTo(output)
	closeErr := output.Close()
	if writeErr != nil {
		os.Remove(tempOutput)
		return mergeStats{}, fmt.Errorf("write merged database: %w", writeErr)
	}
	if closeErr != nil {
		os.Remove(tempOutput)
		return mergeStats{}, fmt.Errorf("close merged database: %w", closeErr)
	}
	if err := os.Rename(tempOutput, outputPath); err != nil {
		os.Remove(tempOutput)
		return mergeStats{}, fmt.Errorf("move merged database: %w", err)
	}
	stats.OutputBytes = written
	log.Printf("merge completed in %s", time.Since(started).Round(time.Second))
	return stats, nil
}
