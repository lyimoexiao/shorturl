package plugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	ManifestVersion = 1
	APIVersion      = "1"

	maxManifestFields   = 64
	maxFieldOptions     = 64
	maxAllowedEntries   = 64
	maxExtensions       = 16
	maxPermissions      = 16
	maxFieldDescription = 2000
	maxFieldPlaceholder = 200
	maxFieldPattern     = 512
)

var (
	pluginIDPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)
	pluginVersionPattern  = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$`)
	pluginEntrypointRegex = regexp.MustCompile(`^[A-Za-z0-9._-]+\.wasm$`)
	pluginFieldKeyRegex   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	pluginHashRegex       = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
)

type FieldOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Field struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Type        string        `json:"type"`
	Format      string        `json:"format,omitempty"`
	Required    bool          `json:"required,omitempty"`
	Default     any           `json:"default,omitempty"`
	Description string        `json:"description,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	Min         *float64      `json:"min,omitempty"`
	Max         *float64      `json:"max,omitempty"`
	Pattern     string        `json:"pattern,omitempty"`
	Options     []FieldOption `json:"options,omitempty"`
	Secret      bool          `json:"secret,omitempty"`
	Rows        int           `json:"rows,omitempty"`
}

type Limits struct {
	TimeoutMS            uint64 `json:"timeout_ms"`
	MemoryMB             int    `json:"memory_mb"`
	MaxHTTPResponseBytes int64  `json:"max_http_response_bytes,omitempty"`
	MaxVarBytes          int64  `json:"max_var_bytes,omitempty"`
}

type Manifest struct {
	ManifestVersion          int      `json:"manifest_version"`
	ID                       string   `json:"id"`
	Name                     string   `json:"name"`
	Version                  string   `json:"version"`
	APIVersion               string   `json:"api_version"`
	Description              string   `json:"description,omitempty"`
	Runtime                  string   `json:"runtime"`
	Entrypoint               string   `json:"entrypoint"`
	EntrypointSHA256         string   `json:"entrypoint_sha256,omitempty"`
	Extensions               []string `json:"extensions"`
	Permissions              []string `json:"permissions"`
	AllowedHosts             []string `json:"allowed_hosts,omitempty"`
	AllowedHostFields        []string `json:"allowed_host_fields,omitempty"`
	AllowPrivateNetworkField string   `json:"allow_private_network_field,omitempty"`
	SecretFields             []string `json:"secret_fields,omitempty"`
	ConfigFields             []Field  `json:"config_fields"`
	TargetFields             []Field  `json:"target_fields"`
	Limits                   Limits   `json:"limits"`
}

func ParseManifest(data []byte) (Manifest, error) {
	var manifest Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("invalid manifest: %w", err)
	}
	if err := NormalizeManifest(&manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func NormalizeManifest(manifest *Manifest) error {
	if manifest.ManifestVersion != ManifestVersion {
		return fmt.Errorf("manifest_version must be %d", ManifestVersion)
	}
	if !pluginIDPattern.MatchString(manifest.ID) {
		return fmt.Errorf("plugin id must contain 3-64 lowercase letters, digits, dots, underscores or hyphens")
	}
	if strings.TrimSpace(manifest.Name) == "" || len(manifest.Name) > 128 {
		return fmt.Errorf("plugin name is required and must be at most 128 characters")
	}
	if !pluginVersionPattern.MatchString(manifest.Version) {
		return fmt.Errorf("plugin version must use semantic versioning")
	}
	if manifest.APIVersion != APIVersion {
		return fmt.Errorf("api_version must be %s", APIVersion)
	}
	if manifest.Runtime != "wasm" {
		return fmt.Errorf("runtime must be wasm")
	}
	if !pluginEntrypointRegex.MatchString(manifest.Entrypoint) {
		return fmt.Errorf("entrypoint must be a top-level .wasm filename")
	}
	if manifest.EntrypointSHA256 != "" {
		if !pluginHashRegex.MatchString(manifest.EntrypointSHA256) {
			return fmt.Errorf("entrypoint_sha256 must be a 64-character hex digest")
		}
		manifest.EntrypointSHA256 = strings.ToLower(manifest.EntrypointSHA256)
	}

	if manifest.Limits.TimeoutMS == 0 {
		manifest.Limits.TimeoutMS = 2000
	}
	if manifest.Limits.TimeoutMS < 100 || manifest.Limits.TimeoutMS > 10000 {
		return fmt.Errorf("limits.timeout_ms must be between 100 and 10000")
	}
	if manifest.Limits.MemoryMB == 0 {
		manifest.Limits.MemoryMB = 64
	}
	if manifest.Limits.MemoryMB < 16 || manifest.Limits.MemoryMB > 256 {
		return fmt.Errorf("limits.memory_mb must be between 16 and 256")
	}
	if manifest.Limits.MaxHTTPResponseBytes == 0 {
		manifest.Limits.MaxHTTPResponseBytes = 1 << 20
	}
	if manifest.Limits.MaxHTTPResponseBytes < 64<<10 || manifest.Limits.MaxHTTPResponseBytes > 8<<20 {
		return fmt.Errorf("limits.max_http_response_bytes must be between 65536 and 8388608")
	}
	if manifest.Limits.MaxVarBytes == 0 {
		manifest.Limits.MaxVarBytes = 1 << 20
	}
	if manifest.Limits.MaxVarBytes < 16<<10 || manifest.Limits.MaxVarBytes > 4<<20 {
		return fmt.Errorf("limits.max_var_bytes must be between 16384 and 4194304")
	}

	manifest.Extensions = uniqueStrings(manifest.Extensions)
	manifest.Permissions = uniqueStrings(manifest.Permissions)
	manifest.AllowedHosts = uniqueStrings(manifest.AllowedHosts)
	manifest.AllowedHostFields = uniqueStrings(manifest.AllowedHostFields)
	if len(manifest.Extensions) > maxExtensions {
		return fmt.Errorf("manifest may declare at most %d extensions", maxExtensions)
	}
	if len(manifest.Permissions) > maxPermissions {
		return fmt.Errorf("manifest may declare at most %d permissions", maxPermissions)
	}
	if len(manifest.AllowedHosts) > maxAllowedEntries || len(manifest.AllowedHostFields) > maxAllowedEntries {
		return fmt.Errorf("manifest may declare at most %d allowed host entries", maxAllowedEntries)
	}
	if manifest.ConfigFields == nil {
		manifest.ConfigFields = []Field{}
	}
	if manifest.TargetFields == nil {
		manifest.TargetFields = []Field{}
	}
	if len(manifest.ConfigFields) > maxManifestFields || len(manifest.TargetFields) > maxManifestFields {
		return fmt.Errorf("manifest may declare at most %d fields per field group", maxManifestFields)
	}

	hasTargetResolve := false
	for _, extension := range manifest.Extensions {
		if extension != "target.resolve" {
			return fmt.Errorf("unsupported extension %q", extension)
		}
		if extension == "target.resolve" {
			hasTargetResolve = true
		}
	}
	if !hasTargetResolve {
		return fmt.Errorf("plugin must implement target.resolve")
	}
	for _, permission := range manifest.Permissions {
		switch permission {
		case "http.request", "secrets.read", "kv.readwrite", "request.read":
		default:
			return fmt.Errorf("unsupported permission %q", permission)
		}
	}

	configFieldMap, err := validateFieldDefinitions(manifest.ConfigFields, true)
	if err != nil {
		return fmt.Errorf("config_fields: %w", err)
	}
	targetFieldMap, err := validateFieldDefinitions(manifest.TargetFields, false)
	if err != nil {
		return fmt.Errorf("target_fields: %w", err)
	}

	secrets := make([]string, 0)
	for _, field := range manifest.ConfigFields {
		if field.Secret {
			secrets = append(secrets, field.Key)
		}
	}
	if len(manifest.SecretFields) > 0 {
		declared := uniqueStrings(manifest.SecretFields)
		if !sameStringSet(declared, secrets) {
			return fmt.Errorf("secret_fields must match config fields marked as secret")
		}
	}
	manifest.SecretFields = secrets
	if len(secrets) > 0 && !hasString(manifest.Permissions, "secrets.read") {
		return fmt.Errorf("secret fields require the secrets.read permission")
	}

	for _, hostField := range manifest.AllowedHostFields {
		field, ok := configFieldMap[hostField]
		if !ok || field.Type != "string" {
			return fmt.Errorf("allowed_host_fields references unknown string field %q", hostField)
		}
	}
	if manifest.AllowPrivateNetworkField != "" {
		field, ok := configFieldMap[manifest.AllowPrivateNetworkField]
		if !ok || field.Type != "boolean" {
			return fmt.Errorf("allow_private_network_field must reference a boolean config field")
		}
	}
	if len(manifest.AllowedHosts) > 0 || len(manifest.AllowedHostFields) > 0 || manifest.AllowPrivateNetworkField != "" {
		if !hasString(manifest.Permissions, "http.request") {
			return fmt.Errorf("HTTP host configuration requires the http.request permission")
		}
	}
	if hasString(manifest.Permissions, "http.request") && len(manifest.AllowedHosts) == 0 && len(manifest.AllowedHostFields) == 0 {
		return fmt.Errorf("http.request requires allowed_hosts or allowed_host_fields")
	}
	for index, host := range manifest.AllowedHosts {
		trimmed := strings.TrimSpace(host)
		if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n/") {
			return fmt.Errorf("allowed_hosts[%d] is invalid", index)
		}
		if strings.Contains(trimmed, "://") {
			parsed, parseErr := url.Parse(trimmed)
			if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return fmt.Errorf("allowed_hosts[%d] must be a host or http(s) origin", index)
			}
		}
		manifest.AllowedHosts[index] = trimmed
	}
	_ = targetFieldMap
	return nil
}

func validateFieldDefinitions(fields []Field, allowSecret bool) (map[string]Field, error) {
	result := make(map[string]Field, len(fields))
	for index := range fields {
		field := &fields[index]
		if !pluginFieldKeyRegex.MatchString(field.Key) {
			return nil, fmt.Errorf("field %d has an invalid key %q", index, field.Key)
		}
		if _, exists := result[field.Key]; exists {
			return nil, fmt.Errorf("duplicate field key %q", field.Key)
		}
		if strings.TrimSpace(field.Label) == "" || len(field.Label) > 100 {
			return nil, fmt.Errorf("field %q must have a label of at most 100 characters", field.Key)
		}
		if len(field.Description) > maxFieldDescription || len(field.Placeholder) > maxFieldPlaceholder {
			return nil, fmt.Errorf("field %q description or placeholder is too long", field.Key)
		}
		switch field.Type {
		case "string", "number", "integer", "boolean", "select":
		default:
			return nil, fmt.Errorf("field %q has unsupported type %q", field.Key, field.Type)
		}
		if field.Secret && (!allowSecret || field.Type != "string") {
			return nil, fmt.Errorf("field %q cannot be a secret", field.Key)
		}
		if field.Secret && field.Default != nil {
			return nil, fmt.Errorf("secret field %q cannot define a default value", field.Key)
		}
		if field.Format != "" {
			if field.Type != "string" || field.Format != "uri" {
				return nil, fmt.Errorf("field %q has unsupported format %q", field.Key, field.Format)
			}
		}
		if field.Rows < 0 || field.Rows > 12 {
			return nil, fmt.Errorf("field %q rows must be between 0 and 12", field.Key)
		}
		if field.Rows > 0 && field.Type != "string" {
			return nil, fmt.Errorf("field %q rows is only valid for string fields", field.Key)
		}
		if field.Pattern != "" {
			if field.Type != "string" {
				return nil, fmt.Errorf("field %q pattern is only valid for string fields", field.Key)
			}
			if len(field.Pattern) > maxFieldPattern {
				return nil, fmt.Errorf("field %q pattern is too long", field.Key)
			}
			if _, err := regexp.Compile(field.Pattern); err != nil {
				return nil, fmt.Errorf("field %q has an invalid pattern: %w", field.Key, err)
			}
		}
		if (field.Min != nil || field.Max != nil) && field.Type != "number" && field.Type != "integer" {
			return nil, fmt.Errorf("field %q min/max is only valid for numeric fields", field.Key)
		}
		if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
			return nil, fmt.Errorf("field %q min cannot exceed max", field.Key)
		}
		if field.Type == "select" {
			if len(field.Options) == 0 {
				return nil, fmt.Errorf("select field %q requires options", field.Key)
			}
			if len(field.Options) > maxFieldOptions {
				return nil, fmt.Errorf("select field %q may declare at most %d options", field.Key, maxFieldOptions)
			}
			seen := make(map[string]struct{}, len(field.Options))
			for _, option := range field.Options {
				if option.Label == "" || option.Value == "" {
					return nil, fmt.Errorf("select field %q has an empty option", field.Key)
				}
				if _, exists := seen[option.Value]; exists {
					return nil, fmt.Errorf("select field %q has duplicate option %q", field.Key, option.Value)
				}
				seen[option.Value] = struct{}{}
			}
		} else if len(field.Options) > 0 {
			return nil, fmt.Errorf("field %q options are only valid for select fields", field.Key)
		}
		if field.Default != nil {
			if err := validateFieldValue(*field, field.Default); err != nil {
				return nil, fmt.Errorf("field %q default value: %w", field.Key, err)
			}
		}
		result[field.Key] = *field
	}
	return result, nil
}

func (m Manifest) HasExtension(extension string) bool {
	return hasString(m.Extensions, extension)
}

func (m Manifest) HasPermission(permission string) bool {
	return hasString(m.Permissions, permission)
}

func (m Manifest) ConfigField(key string) (Field, bool) {
	for _, field := range m.ConfigFields {
		if field.Key == key {
			return field, true
		}
	}
	return Field{}, false
}

func (m Manifest) TargetField(key string) (Field, bool) {
	for _, field := range m.TargetFields {
		if field.Key == key {
			return field, true
		}
	}
	return Field{}, false
}

func ApplyDefaults(fields []Field, values map[string]any) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = value
	}
	for _, field := range fields {
		if _, exists := result[field.Key]; exists || field.Default == nil {
			continue
		}
		result[field.Key] = field.Default
	}
	return result
}

func ValidateConfigValues(fields []Field, values map[string]any, skipRequired map[string]bool) error {
	fieldMap := make(map[string]Field, len(fields))
	for _, field := range fields {
		fieldMap[field.Key] = field
	}
	for key := range values {
		if _, ok := fieldMap[key]; !ok {
			return fmt.Errorf("unknown field %q", key)
		}
	}
	for _, field := range fields {
		value, exists := values[field.Key]
		if !exists || value == nil {
			if field.Required && !skipRequired[field.Key] {
				return fmt.Errorf("%s is required", fieldLabel(field))
			}
			continue
		}
		if err := validateFieldValue(field, value); err != nil {
			return fmt.Errorf("%s: %w", fieldLabel(field), err)
		}
	}
	return nil
}

func validateFieldValue(field Field, value any) error {
	switch field.Type {
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("must be a boolean")
		}
	case "string":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("must be a string")
		}
		if field.Required && strings.TrimSpace(text) == "" {
			return fmt.Errorf("is required")
		}
		if field.Format == "uri" {
			parsed, err := url.ParseRequestURI(text)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				return fmt.Errorf("must be a valid http or https URL")
			}
		}
		if field.Pattern != "" {
			matched, err := regexp.MatchString(field.Pattern, text)
			if err != nil || !matched {
				return fmt.Errorf("does not match the required pattern")
			}
		}
	case "select":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("must be a string")
		}
		found := false
		for _, option := range field.Options {
			if option.Value == text {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("must be one of the configured options")
		}
	case "number", "integer":
		number, ok := numberValue(value)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			return fmt.Errorf("must be a number")
		}
		if field.Type == "integer" && math.Trunc(number) != number {
			return fmt.Errorf("must be an integer")
		}
		if field.Min != nil && number < *field.Min {
			return fmt.Errorf("must be at least %v", *field.Min)
		}
		if field.Max != nil && number > *field.Max {
			return fmt.Errorf("must be at most %v", *field.Max)
		}
	}
	return nil
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

func StringConfig(fields []Field, values map[string]any) map[string]string {
	result := make(map[string]string, len(values))
	for _, field := range fields {
		value, exists := values[field.Key]
		if !exists || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			result[field.Key] = typed
		case bool:
			result[field.Key] = strconv.FormatBool(typed)
		case float64:
			if field.Type == "integer" {
				result[field.Key] = strconv.FormatInt(int64(typed), 10)
			} else {
				result[field.Key] = strconv.FormatFloat(typed, 'f', -1, 64)
			}
		default:
			if number, ok := numberValue(value); ok {
				result[field.Key] = strconv.FormatFloat(number, 'f', -1, 64)
			}
		}
	}
	return result
}

func ConfigHash(values map[string]any) string {
	encoded, _ := json.Marshal(values)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func fieldLabel(field Field) string {
	if strings.TrimSpace(field.Label) != "" {
		return field.Label
	}
	return field.Key
}

func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func sameStringSet(left, right []string) bool {
	return newStringSet(left) == newStringSet(right)
}

func newStringSet(values []string) string {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		seen[value] = true
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sortStrings(keys)
	return strings.Join(keys, "\x00")
}

func hasString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
