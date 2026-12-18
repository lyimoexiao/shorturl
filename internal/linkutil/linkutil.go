package linkutil

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

var (
	domainLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	codePattern        = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)
)

func ValidCode(code string) bool {
	return codePattern.MatchString(code)
}

func NormalizeHost(raw string) string {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	trimmed = strings.TrimSuffix(trimmed, ".")
	if trimmed == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	} else if strings.Count(trimmed, ":") == 1 {
		if index := strings.LastIndexByte(trimmed, ':'); index > 0 {
			trimmed = trimmed[:index]
		}
	}
	trimmed = strings.Trim(trimmed, "[]")
	return trimmed
}

func NormalizeDomain(raw string) (string, bool) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || strings.ContainsAny(trimmed, "/\\@?# \t\r\n") {
		return "", false
	}
	host, port, ok := splitHostPort(trimmed)
	if !ok {
		return "", false
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if host == "" || len(host) > 253 {
		return "", false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || !domainLabelPattern.MatchString(label) {
			return "", false
		}
	}
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "", false
		}
		if number == 80 || number == 443 {
			port = ""
		} else {
			port = strconv.Itoa(number)
		}
	}
	if port != "" {
		return host + ":" + port, true
	}
	return host, true
}

func NormalizeRequestHost(raw, scheme string) string {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" {
		return ""
	}
	host, port, ok := splitHostPort(trimmed)
	if !ok {
		return NormalizeHost(trimmed)
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if host == "" {
		return ""
	}
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil {
			port = ""
		} else if (strings.EqualFold(scheme, "https") && number == 443) || (!strings.EqualFold(scheme, "https") && number == 80) {
			port = ""
		} else {
			port = strconv.Itoa(number)
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return host + ":" + port
	}
	return host
}

func splitHostPort(value string) (string, string, bool) {
	if host, port, err := net.SplitHostPort(value); err == nil {
		return host, port, true
	}
	colons := strings.Count(value, ":")
	if colons == 0 {
		return value, "", true
	}
	if colons > 1 {
		return "", "", false
	}
	index := strings.LastIndexByte(value, ':')
	host, port := value[:index], value[index+1:]
	if host == "" || port == "" {
		return "", "", false
	}
	return host, port, true
}

func CacheKey(domain, code string) string {
	if domain == "" {
		return "link:" + code
	}
	return "link:" + domain + ":" + code
}

func MissKey(domain, code string) string {
	return "linkmiss:" + domain + ":" + code
}

func SelectionKey(domain, code string) string {
	return domain + "|" + code
}
