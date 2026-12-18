package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const (
	maxHTTPRequestBody = 256 << 10
	maxHTTPHeaders     = 32
	maxHTTPHeaderValue = 2048
)

type HTTPRequest struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body,omitempty"`
	TimeoutMS int               `json:"timeout_ms,omitempty"`
}

type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body"`
	Error   string            `json:"error,omitempty"`
}

type HTTPCapability struct {
	origins          map[string]struct{}
	hosts            map[string]struct{}
	allowPrivate     bool
	maxResponseBytes int64
	client           *http.Client
}

func NewHTTPCapability(manifest Manifest, config map[string]any) (*HTTPCapability, error) {
	capability := &HTTPCapability{
		origins:          make(map[string]struct{}),
		hosts:            make(map[string]struct{}),
		maxResponseBytes: manifest.Limits.MaxHTTPResponseBytes,
	}
	if capability.maxResponseBytes <= 0 {
		capability.maxResponseBytes = 1 << 20
	}
	for _, host := range manifest.AllowedHosts {
		trimmed := strings.TrimSpace(host)
		if strings.Contains(trimmed, "://") {
			parsed, err := url.Parse(trimmed)
			if err != nil {
				return nil, fmt.Errorf("invalid allowed host %q", trimmed)
			}
			origin, err := canonicalOrigin(parsed)
			if err != nil {
				return nil, fmt.Errorf("invalid allowed host %q: %w", trimmed, err)
			}
			capability.origins[origin] = struct{}{}
		} else if trimmed != "" {
			capability.hosts[strings.ToLower(trimmed)] = struct{}{}
		}
	}
	for _, fieldKey := range manifest.AllowedHostFields {
		raw, ok := config[fieldKey].(string)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("config field %s must be a valid HTTP base URL", fieldKey)
		}
		origin, err := canonicalOrigin(parsed)
		if err != nil {
			return nil, fmt.Errorf("config field %s: %w", fieldKey, err)
		}
		capability.origins[origin] = struct{}{}
	}
	if manifest.AllowPrivateNetworkField != "" {
		if value, ok := config[manifest.AllowPrivateNetworkField].(bool); ok {
			capability.allowPrivate = value
		}
	}
	capability.client = newSafeHTTPClient(capability.allowPrivate)
	return capability, nil
}

func (c *HTTPCapability) Do(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	method := strings.ToUpper(strings.TrimSpace(request.Method))
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodHead:
	default:
		return HTTPResponse{}, fmt.Errorf("HTTP method %s is not allowed", method)
	}
	if len(request.Body) > maxHTTPRequestBody {
		return HTTPResponse{}, fmt.Errorf("request body exceeds %d bytes", maxHTTPRequestBody)
	}
	parsed, err := url.Parse(request.URL)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("invalid request URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return HTTPResponse{}, fmt.Errorf("only http and https URLs are allowed")
	}
	if parsed.Host == "" || parsed.User != nil {
		return HTTPResponse{}, fmt.Errorf("request URL is not allowed")
	}
	if !c.allowed(parsed) {
		return HTTPResponse{}, fmt.Errorf("HTTP request to %s is not allowed", parsed.Host)
	}
	if len(request.Headers) > maxHTTPHeaders {
		return HTTPResponse{}, fmt.Errorf("too many request headers")
	}
	for name, value := range request.Headers {
		if !validRequestHeader(name, value) {
			return HTTPResponse{}, fmt.Errorf("request header %q is not allowed", name)
		}
	}

	requestCtx := ctx
	cancel := func() {}
	if request.TimeoutMS > 0 {
		timeout := time.Duration(request.TimeoutMS) * time.Millisecond
		if timeout < 100*time.Millisecond || timeout > 10*time.Second {
			return HTTPResponse{}, fmt.Errorf("request timeout must be between 100 and 10000 milliseconds")
		}
		requestCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	var body io.Reader
	if request.Body != "" {
		body = strings.NewReader(request.Body)
	}
	httpRequest, err := http.NewRequestWithContext(requestCtx, method, parsed.String(), body)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("create request: %w", err)
	}
	for name, value := range request.Headers {
		httpRequest.Header.Set(name, value)
	}
	response, err := c.client.Do(httpRequest)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("HTTP request failed")
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, c.maxResponseBytes+1))
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("read HTTP response")
	}
	if int64(len(payload)) > c.maxResponseBytes {
		return HTTPResponse{}, fmt.Errorf("HTTP response exceeds %d bytes", c.maxResponseBytes)
	}
	headers := make(map[string]string)
	count := 0
	for name, values := range response.Header {
		if count >= maxHTTPHeaders {
			break
		}
		lower := strings.ToLower(name)
		if lower == "set-cookie" || lower == "connection" || lower == "transfer-encoding" {
			continue
		}
		joined := strings.Join(values, ", ")
		if len(joined) > maxHTTPHeaderValue {
			joined = joined[:maxHTTPHeaderValue]
		}
		headers[name] = joined
		count++
	}
	return HTTPResponse{
		Status:  response.StatusCode,
		Headers: headers,
		Body:    string(payload),
	}, nil
}

func (c *HTTPCapability) allowed(target *url.URL) bool {
	origin, err := canonicalOrigin(target)
	if err == nil {
		if _, ok := c.origins[origin]; ok {
			return true
		}
	}
	host := strings.ToLower(target.Host)
	if _, ok := c.hosts[host]; ok {
		return true
	}
	hostname := strings.ToLower(target.Hostname())
	_, ok := c.hosts[hostname]
	return ok
}

func canonicalOrigin(target *url.URL) (string, error) {
	scheme := strings.ToLower(target.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("unsupported URL scheme")
	}
	hostname := strings.ToLower(target.Hostname())
	if hostname == "" {
		return "", fmt.Errorf("missing host")
	}
	port := target.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return scheme + "://" + net.JoinHostPort(hostname, port), nil
}

func validRequestHeader(name, value string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || len(name) > 128 || len(value) > maxHTTPHeaderValue {
		return false
	}
	switch lower {
	case "host", "content-length", "transfer-encoding", "connection", "upgrade", "proxy-authorization", "proxy-connection", "te", "trailer", "cookie":
		return false
	}
	if strings.ContainsAny(name, "\r\n:") || strings.ContainsAny(value, "\r\n") {
		return false
	}
	return true
}

func newSafeHTTPClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("invalid dial address")
			}
			ip, err := resolveAllowedIP(ctx, host, allowPrivate)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		},
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func resolveAllowedIP(ctx context.Context, host string, allowPrivate bool) (netip.Addr, error) {
	if address, err := netip.ParseAddr(host); err == nil {
		address = address.Unmap()
		if disallowedIP(address, allowPrivate) {
			return netip.Addr{}, errors.New("target address is not allowed")
		}
		return address, nil
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addresses) == 0 {
		return netip.Addr{}, errors.New("could not resolve target host")
	}
	resolved := make([]netip.Addr, 0, len(addresses))
	for _, item := range addresses {
		address, ok := netip.AddrFromSlice(item.IP)
		if !ok {
			return netip.Addr{}, errors.New("target host resolved to an invalid address")
		}
		address = address.Unmap()
		if disallowedIP(address, allowPrivate) {
			return netip.Addr{}, errors.New("target address is not allowed")
		}
		resolved = append(resolved, address)
	}
	return resolved[0], nil
}

func disallowedIP(address netip.Addr, allowPrivate bool) bool {
	address = address.Unmap()
	if !address.IsValid() {
		return true
	}
	if address.IsUnspecified() || address.IsMulticast() || address.IsInterfaceLocalMulticast() || address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() {
		return true
	}
	for _, metadata := range []netip.Addr{
		netip.MustParseAddr("169.254.169.254"),
		netip.MustParseAddr("100.100.100.200"),
		netip.MustParseAddr("fd00:ec2::254"),
	} {
		if address == metadata {
			return true
		}
	}
	if !allowPrivate && (address.IsPrivate() || address.IsLoopback() || isCGNAT(address) || isSpecialUse(address)) {
		return true
	}
	return false
}

func isCGNAT(address netip.Addr) bool {
	if !address.Is4() {
		return false
	}
	prefix := netip.MustParsePrefix("100.64.0.0/10")
	return prefix.Contains(address)
}

func isSpecialUse(address netip.Addr) bool {
	prefixes := []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001:db8::/32"),
	}
	for _, prefix := range prefixes {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}
