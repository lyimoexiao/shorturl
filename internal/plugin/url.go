package plugin

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

func ValidateResolvedURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("resolved URL is empty")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", fmt.Errorf("resolved URL contains whitespace")
	}
	parsed, err := url.ParseRequestURI(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolved URL is invalid")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("resolved URL must use http or https")
	}
	if parsed.Host == "" || parsed.User != nil {
		return "", fmt.Errorf("resolved URL has an invalid host")
	}
	return trimmed, nil
}

func SanitizeURLForLog(raw string) string {
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return ""
	}
	parsed.User = nil
	parsed.Fragment = ""
	if parsed.RawQuery != "" {
		parts := strings.Split(parsed.RawQuery, "&")
		for index, part := range parts {
			if equals := strings.IndexByte(part, '='); equals >= 0 {
				parts[index] = part[:equals] + "=***"
			} else {
				parts[index] = part + "=***"
			}
		}
		parsed.RawQuery = strings.Join(parts, "&")
	}
	return parsed.String()
}

func sanitizeMessage(message string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(message, "\r", " "), "\n", " "))
	if len(trimmed) > 300 {
		trimmed = trimmed[:300]
	}
	return trimmed
}

func redactSecrets(message string, secrets map[string]string) string {
	if message == "" || len(secrets) == 0 {
		return message
	}
	values := make([]string, 0, len(secrets))
	for _, value := range secrets {
		if value != "" {
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	for _, value := range values {
		message = strings.ReplaceAll(message, value, "[REDACTED]")
	}
	return message
}
