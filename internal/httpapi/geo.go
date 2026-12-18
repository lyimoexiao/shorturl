package httpapi

import (
	"net"
	"net/http"
	"strings"

	"github.com/lyimoexiao/shorturl/internal/geo"
)

type geoLookupResponse struct {
	IP string `json:"ip"`
	geo.Location
}

func (s *Server) geoLookup(w http.ResponseWriter, r *http.Request) {
	values, exists := r.URL.Query()["ip"]
	if !exists {
		writeError(w, http.StatusBadRequest, "ip query parameter is required")
		return
	}
	if len(values) != 1 {
		writeError(w, http.StatusBadRequest, "invalid ip")
		return
	}
	rawIP := strings.TrimSpace(values[0])
	if rawIP == "" || len(rawIP) > maxLogIPFilterLength {
		writeError(w, http.StatusBadRequest, "invalid ip")
		return
	}
	parsedIP := net.ParseIP(rawIP)
	if parsedIP == nil {
		writeError(w, http.StatusBadRequest, "invalid ip")
		return
	}
	if s.geo == nil {
		writeError(w, http.StatusServiceUnavailable, "geoip database is not configured")
		return
	}
	ip := parsedIP.String()
	writeJSON(w, http.StatusOK, geoLookupResponse{
		IP:       ip,
		Location: s.geo.Lookup(ip),
	})
}
