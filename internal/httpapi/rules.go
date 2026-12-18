package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/lyimoexiao/shorturl/internal/geo"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/plugin"
)

const (
	maxLinkRules          = 64
	maxRulePriority       = 9999
	maxRulePatternBytes   = 2048
	maxRuleTargetURLBytes = 4096
)

type ruleEvaluation struct {
	TargetURL     string
	Allowed       bool
	Action        string
	HTML          string
	Message       string
	PluginID      string
	SkippedGuards map[string]bool
}

func (s *Server) prepareLinkRules(input []model.Rule, admin bool) ([]model.Rule, string) {
	if len(input) > maxLinkRules {
		return nil, "too many link rules"
	}
	rules := make([]model.Rule, 0, len(input))
	for _, raw := range input {
		rule := raw
		rule.Type = strings.ToLower(strings.TrimSpace(rule.Type))
		rule.Mode = strings.ToLower(strings.TrimSpace(rule.Mode))
		rule.CountryCode = strings.ToUpper(strings.TrimSpace(rule.CountryCode))
		rule.PluginID = strings.TrimSpace(rule.PluginID)
		rule.TargetURL = strings.TrimSpace(rule.TargetURL)
		if rule.Priority < 0 || rule.Priority > maxRulePriority {
			return nil, "rule priority must be between 0 and 9999"
		}
		if len(rule.Pattern) > maxRulePatternBytes {
			return nil, "rule pattern is too long"
		}
		if rule.TargetURL != "" && (len(rule.TargetURL) > maxRuleTargetURLBytes || !validURL(rule.TargetURL)) {
			return nil, "rule target URL must be a valid http or https URL"
		}
		switch rule.Type {
		case "geo":
			if rule.CountryCode == "" || len(rule.CountryCode) > 8 {
				return nil, "geo rule requires a valid country_code"
			}
			rule.Mode = ""
			rule.Pattern = ""
			rule.PluginID = ""
			rule.Config = nil
		case "ua", "ref":
			if rule.Mode != "allow" && rule.Mode != "deny" {
				return nil, "rule mode must be allow or deny"
			}
			if strings.TrimSpace(rule.Pattern) == "" {
				return nil, "rule pattern is required"
			}
			rule.CountryCode = ""
			rule.PluginID = ""
			rule.Config = nil
		case "plugin":
			if s.plugins == nil {
				return nil, "plugin service is unavailable"
			}
			if rule.PluginID == "" {
				return nil, "plugin rule requires plugin_id"
			}
			normalizedConfig, err := s.plugins.ValidateRuleForUser(rule.PluginID, rule.Config, admin)
			if err != nil {
				return nil, pluginRuleErrorMessage(err)
			}
			rule.Mode = ""
			rule.Pattern = ""
			rule.CountryCode = ""
			rule.Config = normalizedConfig
		default:
			return nil, "rule type must be geo, ua, ref or plugin"
		}
		rules = append(rules, rule)
	}
	return rules, ""
}

func pluginRuleErrorMessage(err error) string {
	var pluginErr *plugin.Error
	if errors.As(err, &pluginErr) {
		return pluginErr.Message
	}
	return "plugin rule is unavailable"
}

func (s *Server) evaluateRules(ctx context.Context, link model.Link, r *http.Request, location geo.Location, ip string) (ruleEvaluation, error) {
	rules := parseRules(link.RulesJSON)
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].Priority > rules[j].Priority })
	country := location.CountryCode
	ua := r.UserAgent()
	referrer := r.Referer()
	uaHasAllow, uaAllowed := false, false
	refHasAllow, refAllowed := false, false
	override := ""
	result := ruleEvaluation{Allowed: true, Action: "allow"}
	requestContext := s.pluginRequestContext(r, link, location, ip, "")
	cleared := s.challengeCleared(r)

	for _, rule := range rules {
		ruleType := strings.ToLower(strings.TrimSpace(rule.Type))
		if ruleType == "ua" && strings.EqualFold(rule.Mode, "allow") {
			uaHasAllow = true
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "allow") {
			refHasAllow = true
		}
		if ruleType == "plugin" {
			if s.plugins == nil {
				return ruleEvaluation{}, errors.New("plugin service is unavailable")
			}
			pluginID := strings.TrimSpace(rule.PluginID)
			if pluginID == "" {
				return ruleEvaluation{}, errors.New("plugin rule is invalid")
			}
			if result.SkippedGuards == nil {
				result.SkippedGuards = make(map[string]bool)
			}
			result.SkippedGuards[pluginID] = true
			pluginResult, err := s.plugins.EvaluateRule(ctx, pluginID, rule.Config, requestContext, cleared)
			if err != nil {
				return ruleEvaluation{}, err
			}
			switch pluginResult.Action {
			case "deny":
				result.Allowed = false
				result.Action = "deny"
				result.Message = pluginResult.Message
				result.PluginID = pluginID
				return result, nil
			case "page":
				if pluginResult.Matched && override == "" && validURL(rule.TargetURL) {
					override = rule.TargetURL
				}
				result.TargetURL = override
				result.Action = "page"
				result.HTML = pluginResult.HTML
				result.Message = pluginResult.Message
				result.PluginID = pluginID
				return result, nil
			case "allow":
				if pluginResult.Matched && override == "" && validURL(rule.TargetURL) {
					override = rule.TargetURL
				}
				continue
			}
			return ruleEvaluation{}, errors.New("plugin returned an invalid rule action")
		}

		matched := false
		switch ruleType {
		case "geo":
			matched = country != "" && strings.EqualFold(rule.CountryCode, country)
		case "ua":
			matched = matchPattern(rule.Pattern, ua)
		case "ref":
			matched = matchPattern(rule.Pattern, referrer)
		}
		if !matched {
			continue
		}
		if ruleType == "ua" && strings.EqualFold(rule.Mode, "deny") {
			result.Allowed = false
			result.Action = "deny"
			return result, nil
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "deny") {
			result.Allowed = false
			result.Action = "deny"
			return result, nil
		}
		if ruleType == "ua" && strings.EqualFold(rule.Mode, "allow") {
			uaAllowed = true
		}
		if ruleType == "ref" && strings.EqualFold(rule.Mode, "allow") {
			refAllowed = true
		}
		if override == "" && rule.TargetURL != "" && validURL(rule.TargetURL) {
			override = rule.TargetURL
		}
	}
	if uaHasAllow && !uaAllowed {
		result.Allowed = false
		result.Action = "deny"
		return result, nil
	}
	if refHasAllow && !refAllowed {
		result.Allowed = false
		result.Action = "deny"
		return result, nil
	}
	result.TargetURL = override
	return result, nil
}

func (s *Server) pluginRequestContext(r *http.Request, link model.Link, location geo.Location, ip, targetURL string) map[string]any {
	context := map[string]any{
		"link_code":    link.Code,
		"code":         link.Code,
		"country_code": location.CountryCode,
		"client_ip":    ip,
		"user_agent":   r.UserAgent(),
		"referer":      r.Referer(),
		"path":         r.URL.Path,
		"method":       r.Method,
		"host":         requestDomain(r),
		"base_url":     s.publicBaseURL(r),
	}
	if targetURL != "" {
		context["target_url"] = targetURL
	}
	return context
}

func (s *Server) challengeCleared(r *http.Request) func(pluginID string, revision uint) bool {
	return func(pluginID string, revision uint) bool {
		if s.plugins == nil {
			return false
		}
		cookie, err := r.Cookie(challengeCookieName(pluginID))
		if err != nil {
			return false
		}
		return s.plugins.ValidateChallengeCookie(pluginID, revision, cookie.Value, time.Now())
	}
}
