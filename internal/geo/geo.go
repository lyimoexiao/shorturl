package geo

import (
	"fmt"
	"net"
	"sync"

	"github.com/oschwald/maxminddb-golang"
)

type Lookup struct {
	reader *maxminddb.Reader
	mu     sync.RWMutex
}

func Open(path string) (*Lookup, error) {
	reader, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open geoip database: %w", err)
	}
	return &Lookup{reader: reader}, nil
}

func (l *Lookup) Close() error { return l.reader.Close() }

func (l *Lookup) Country(ipAddress string) string {
	if l == nil {
		return ""
	}
	ip := net.ParseIP(ipAddress)
	if ip == nil {
		return ""
	}
	var record struct {
		Country struct {
			ISOCode string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if err := l.reader.Lookup(ip, &record); err != nil {
		return ""
	}
	return record.Country.ISOCode
}
