package geo

import (
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/oschwald/maxminddb-golang"
)

const mergedDatabaseType = "ShortURL-GeoIP"

type Location struct {
	CountryCode     string `json:"country_code,omitempty"`
	CountryName     string `json:"country_name,omitempty"`
	Province        string `json:"province,omitempty"`
	City            string `json:"city,omitempty"`
	County          string `json:"county,omitempty"`
	ASN             uint32 `json:"asn,omitempty"`
	ASNOrganization string `json:"asn_organization,omitempty"`
	ISP             string `json:"isp,omitempty"`
}

type Lookup struct {
	reader *maxminddb.Reader
	merged bool
	mu     sync.RWMutex
}

func Open(path string) (*Lookup, error) {
	reader, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open geoip database: %w", err)
	}
	return &Lookup{
		reader: reader,
		merged: strings.EqualFold(reader.Metadata.DatabaseType, mergedDatabaseType),
	}, nil
}

func (l *Lookup) Close() error { return l.reader.Close() }

func (l *Lookup) DatabaseType() string {
	if l == nil {
		return ""
	}
	return l.reader.Metadata.DatabaseType
}

func (l *Lookup) Lookup(ipAddress string) Location {
	if l == nil {
		return Location{}
	}
	ip := net.ParseIP(strings.TrimSpace(ipAddress))
	if ip == nil {
		return Location{}
	}
	l.mu.RLock()
	defer l.mu.RUnlock()

	if l.merged {
		var record mergedRecord
		if err := l.reader.Lookup(ip, &record); err != nil {
			return Location{}
		}
		return record.location()
	}

	var record maxmindRecord
	if err := l.reader.Lookup(ip, &record); err != nil {
		return Location{}
	}
	return record.location()
}

func (l *Lookup) Country(ipAddress string) string {
	return l.Lookup(ipAddress).CountryCode
}

type mergedRecord struct {
	CountryCode     string `maxminddb:"country_code"`
	CountryName     string `maxminddb:"country_name"`
	Province        string `maxminddb:"province"`
	City            string `maxminddb:"city"`
	County          string `maxminddb:"county"`
	ASN             uint32 `maxminddb:"asn"`
	ASNOrganization string `maxminddb:"asn_organization"`
	ISP             string `maxminddb:"isp"`
}

func (r mergedRecord) location() Location {
	return Location{
		CountryCode:     strings.ToUpper(strings.TrimSpace(r.CountryCode)),
		CountryName:     strings.TrimSpace(r.CountryName),
		Province:        strings.TrimSpace(r.Province),
		City:            strings.TrimSpace(r.City),
		County:          strings.TrimSpace(r.County),
		ASN:             r.ASN,
		ASNOrganization: strings.TrimSpace(r.ASNOrganization),
		ISP:             strings.TrimSpace(r.ISP),
	}
}

type localizedNames struct {
	ZhCN string `maxminddb:"zh-CN"`
	En   string `maxminddb:"en"`
}

func (n localizedNames) pick() string {
	if value := strings.TrimSpace(n.ZhCN); value != "" {
		return value
	}
	return strings.TrimSpace(n.En)
}

type maxmindCountry struct {
	ISOCode string         `maxminddb:"iso_code"`
	Names   localizedNames `maxminddb:"names"`
}

type maxmindRecord struct {
	Country struct {
		ISOCode string         `maxminddb:"iso_code"`
		Names   localizedNames `maxminddb:"names"`
	} `maxminddb:"country"`
	RegisteredCountry maxmindCountry `maxminddb:"registered_country"`
	Subdivisions      []struct {
		Names localizedNames `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names localizedNames `maxminddb:"names"`
	} `maxminddb:"city"`
	AutonomousSystemNumber       uint32 `maxminddb:"autonomous_system_number"`
	AutonomousSystemOrganization string `maxminddb:"autonomous_system_organization"`
}

func (r maxmindRecord) location() Location {
	countryCode := strings.ToUpper(strings.TrimSpace(r.Country.ISOCode))
	countryName := r.Country.Names.pick()
	if countryCode == "" {
		countryCode = strings.ToUpper(strings.TrimSpace(r.RegisteredCountry.ISOCode))
	}
	if countryName == "" {
		countryName = r.RegisteredCountry.Names.pick()
	}
	location := Location{
		CountryCode:     countryCode,
		CountryName:     countryName,
		City:            r.City.Names.pick(),
		ASN:             r.AutonomousSystemNumber,
		ASNOrganization: strings.TrimSpace(r.AutonomousSystemOrganization),
	}
	if len(r.Subdivisions) > 0 {
		location.Province = r.Subdivisions[0].Names.pick()
	}
	if len(r.Subdivisions) > 1 {
		location.County = r.Subdivisions[1].Names.pick()
	}
	return location
}
