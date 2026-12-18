package plugin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"

	"github.com/lyimoexiao/shorturl/internal/linkutil"
	"github.com/lyimoexiao/shorturl/internal/model"
)

const (
	defaultPluginCodeLength = 7
	maxPluginCacheTTL       = 86400
)

type auditActorContextKey struct{}

type auditActor struct {
	UserID uint
	IP     string
}

func WithAuditActor(ctx context.Context, userID uint, ip string) context.Context {
	return context.WithValue(ctx, auditActorContextKey{}, auditActor{UserID: userID, IP: ip})
}

func auditActorFromContext(ctx context.Context) (auditActor, bool) {
	actor, ok := ctx.Value(auditActorContextKey{}).(auditActor)
	return actor, ok && actor.UserID != 0
}

func (s *Service) createLinkHandler(pluginID string) func(ctx context.Context, input CreateLinkInput) CreateLinkResult {
	return func(ctx context.Context, input CreateLinkInput) CreateLinkResult {
		return s.createLinkFromPlugin(ctx, pluginID, input)
	}
}

func (s *Service) createLinkFromPlugin(ctx context.Context, pluginID string, input CreateLinkInput) CreateLinkResult {
	record, manifest, config, secrets, err := s.loadState(pluginID)
	if err != nil {
		return createLinkError(err)
	}
	if !record.Enabled {
		return CreateLinkResult{ErrorCode: ErrorDisabled, Message: "plugin is disabled"}
	}
	if !manifest.HasPermission("links.write") {
		return CreateLinkResult{ErrorCode: ErrorForbidden, Message: "plugin is not allowed to create links"}
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return CreateLinkResult{ErrorCode: ErrorNotConfigured, Message: "plugin configuration is incomplete"}
	}
	destination, err := ValidateResolvedURL(input.DestinationURL)
	if err != nil {
		return CreateLinkResult{ErrorCode: ErrorInvalid, Message: "destination URL must be a valid http or https URL"}
	}
	domain := ""
	if strings.TrimSpace(input.Domain) != "" {
		normalized, valid := linkutil.NormalizeDomain(input.Domain)
		if !valid {
			return CreateLinkResult{ErrorCode: ErrorInvalid, Message: "domain is invalid"}
		}
		if err := s.ValidateDomainAllowed(normalized); err != nil {
			return createLinkError(err)
		}
		domain = normalized
	}
	ttl := 0
	if input.CacheTTLSeconds != nil {
		ttl = *input.CacheTTLSeconds
		if ttl < 0 || ttl > maxPluginCacheTTL {
			return CreateLinkResult{ErrorCode: ErrorInvalid, Message: "cache_ttl_seconds must be between 0 and 86400"}
		}
	}
	active := true
	if input.Active != nil {
		active = *input.Active
	}
	code := strings.TrimSpace(input.Code)
	generate := code == ""
	if !generate && !linkutil.ValidCode(code) {
		return CreateLinkResult{ErrorCode: ErrorInvalid, Message: "code must contain 2-64 letters, numbers, _ or -"}
	}
	codeLength := input.CodeLength
	if codeLength < 4 || codeLength > 64 {
		codeLength = defaultPluginCodeLength
	}
	targetsJSON, _ := json.Marshal([]model.RedirectTarget{{Type: "url", URL: destination, Weight: 1}})
	attempts := 1
	if generate {
		attempts = 5
	}
	var link model.Link
	for attempt := 0; attempt < attempts; attempt++ {
		if generate {
			code = randomPluginCode(codeLength)
		}
		link = model.Link{
			Code:                 code,
			Domain:               domain,
			DestinationURL:       destination,
			RoutingMode:          "single",
			TargetsJSON:          string(targetsJSON),
			ProbeEnabled:         false,
			ProbeIntervalSeconds: 30,
			ProbeStatusCodesJSON: "[]",
			CacheTTLSeconds:      ttl,
			OwnerID:              0,
			Active:               active,
			ExpiresAt:            input.ExpiresAt,
			RulesJSON:            "[]",
		}
		err = s.store.DB.WithContext(ctx).Create(&link).Error
		if err == nil {
			break
		}
		if !generate {
			break
		}
	}
	if err != nil {
		return CreateLinkResult{ErrorCode: ErrorConflict, Message: "code already exists or link is invalid"}
	}
	if s.cache != nil {
		s.cache.Delete(linkutil.CacheKey(domain, code))
		s.cache.Delete(linkutil.MissKey(domain, code))
	}
	if actor, ok := auditActorFromContext(ctx); ok {
		userID := actor.UserID
		detail, _ := json.Marshal(map[string]any{
			"domain":          link.Domain,
			"destination_url": link.DestinationURL,
			"plugin_id":       pluginID,
			"routing_mode":    link.RoutingMode,
			"target_count":    1,
			"target_types":    []string{"url"},
		})
		_ = s.store.DB.WithContext(ctx).Create(&model.AuditLog{
			UserID:       &userID,
			Action:       "create",
			ResourceType: "link",
			ResourceID:   link.Code,
			DetailJSON:   string(detail),
			IP:           actor.IP,
		}).Error
	}
	return CreateLinkResult{OK: true, ID: link.ID, Code: link.Code, Domain: link.Domain}
}

func createLinkError(err error) CreateLinkResult {
	var pluginErr *Error
	if errors.As(err, &pluginErr) {
		return CreateLinkResult{ErrorCode: pluginErr.Code, Message: pluginErr.Message}
	}
	return CreateLinkResult{ErrorCode: ErrorUnavailable, Message: "could not create link"}
}

func randomPluginCode(size int) string {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return strings.Repeat("a", size)
	}
	for index := range buffer {
		buffer[index] = alphabet[int(buffer[index])%len(alphabet)]
	}
	return string(buffer)
}
