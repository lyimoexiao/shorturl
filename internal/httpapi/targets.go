package httpapi

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/lyimoexiao/shorturl/internal/linkutil"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/plugin"
)

const (
	routingSingle       = "single"
	routingRoundRobin   = "round_robin"
	routingFailover     = "failover"
	defaultProbeSeconds = 30
	maxProbeSeconds     = 3600
	maxRedirectTargets  = 20
	maxTargetWeight     = 1000
	maxProbeStatusCodes = 30
)

func (s *Server) prepareLinkTargets(input linkRequest, admin bool) ([]model.RedirectTarget, string, string, int, string) {
	rawTargets := input.Targets
	if len(rawTargets) == 0 {
		rawTargets = []model.RedirectTarget{{Type: "url", URL: input.DestinationURL, Weight: 1}}
	}
	if len(rawTargets) > maxRedirectTargets {
		return nil, "", "", 0, "too many redirect targets"
	}

	targets := make([]model.RedirectTarget, 0, len(rawTargets))
	seen := make(map[string]struct{}, len(rawTargets))
	destinationURL := ""
	for _, rawTarget := range rawTargets {
		target := normalizeRedirectTarget(rawTarget)
		switch target.Type {
		case "url":
			target.URL = strings.TrimSpace(target.URL)
			if !validURL(target.URL) {
				return nil, "", "", 0, "target URLs must be valid http or https URLs"
			}
			target.PluginID = ""
			target.Config = nil
			if destinationURL == "" {
				destinationURL = target.URL
			}
		case "plugin":
			if s.plugins == nil {
				return nil, "", "", 0, "plugin service is unavailable"
			}
			target.PluginID = strings.TrimSpace(target.PluginID)
			if target.PluginID == "" {
				return nil, "", "", 0, "plugin target requires plugin_id"
			}
			normalizedConfig, err := s.plugins.ValidateTargetForUser(target.PluginID, target.Config, admin)
			if err != nil {
				return nil, "", "", 0, pluginTargetErrorMessage(err)
			}
			target.URL = ""
			target.Config = normalizedConfig
		default:
			return nil, "", "", 0, "target type must be url or plugin"
		}
		weight := target.Weight
		if weight == 0 {
			weight = 1
		}
		if weight < 1 || weight > maxTargetWeight {
			return nil, "", "", 0, "target weights must be between 1 and 1000"
		}
		target.Weight = weight
		key := redirectTargetKey(target)
		if _, exists := seen[key]; exists {
			return nil, "", "", 0, "duplicate redirect targets are not allowed"
		}
		seen[key] = struct{}{}
		targets = append(targets, target)
	}

	mode := strings.ToLower(strings.TrimSpace(input.RoutingMode))
	if mode == "" {
		if len(targets) > 1 {
			mode = routingRoundRobin
		} else {
			mode = routingSingle
		}
	}
	switch mode {
	case routingSingle:
		if len(targets) != 1 {
			return nil, "", "", 0, "single routing mode supports exactly 1 redirect target"
		}
	case routingRoundRobin, routingFailover:
		if len(targets) < 2 {
			return nil, "", "", 0, "round_robin and failover require at least 2 redirect targets"
		}
	default:
		return nil, "", "", 0, "routing_mode must be single, round_robin or failover"
	}

	probeSeconds := input.ProbeIntervalSeconds
	if probeSeconds == 0 {
		probeSeconds = s.settingsSnapshot().DefaultProbeIntervalSeconds
		if probeSeconds < 1 || probeSeconds > maxProbeSeconds {
			probeSeconds = defaultProbeSeconds
		}
	}
	if probeSeconds < 1 || probeSeconds > maxProbeSeconds {
		return nil, "", "", 0, "probe_interval_seconds must be between 1 and 3600"
	}
	if mode != routingRoundRobin {
		for index := range targets {
			targets[index].Weight = 1
		}
	}
	return targets, destinationURL, mode, probeSeconds, ""
}

func prepareProbeStatusCodes(input []int) ([]int, string) {
	if len(input) > maxProbeStatusCodes {
		return nil, "too many probe status codes"
	}
	codes := make([]int, 0, len(input))
	seen := make(map[int]struct{}, len(input))
	for _, code := range input {
		if code < 100 || code > 599 {
			return nil, "probe status codes must be between 100 and 599"
		}
		if _, exists := seen[code]; exists {
			continue
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
	}
	sort.Ints(codes)
	return codes, ""
}

func resolveProbeEnabled(input *bool, mode string, fallback bool) bool {
	switch mode {
	case routingFailover:
		return true
	case routingRoundRobin:
		if input != nil {
			return *input
		}
		return fallback
	default:
		return false
	}
}

func linkTargets(link model.Link) []model.RedirectTarget {
	targets := []model.RedirectTarget{}
	if link.TargetsJSON != "" {
		var parsed []model.RedirectTarget
		if err := unmarshalJSON(link.TargetsJSON, &parsed); err == nil && len(parsed) > 0 {
			targets = parsed
		}
	}
	if len(targets) == 0 && link.DestinationURL != "" {
		targets = []model.RedirectTarget{{Type: "url", URL: link.DestinationURL, Weight: 1}}
	}
	for index := range targets {
		targets[index] = normalizeRedirectTarget(targets[index])
		if targets[index].Weight < 1 {
			targets[index].Weight = 1
		}
		if targets[index].Weight > maxTargetWeight {
			targets[index].Weight = maxTargetWeight
		}
	}
	return targets
}

func linkRoutingMode(link model.Link, targetCount int) string {
	mode := strings.ToLower(strings.TrimSpace(link.RoutingMode))
	switch mode {
	case routingSingle, routingRoundRobin, routingFailover:
		return mode
	}
	if targetCount > 1 {
		return routingRoundRobin
	}
	return routingSingle
}

func linkProbeInterval(link model.Link) int {
	if link.ProbeIntervalSeconds < 1 || link.ProbeIntervalSeconds > maxProbeSeconds {
		return defaultProbeSeconds
	}
	return link.ProbeIntervalSeconds
}

func linkProbeEnabled(link model.Link, mode string) bool {
	switch mode {
	case routingFailover:
		return true
	case routingRoundRobin:
		return link.ProbeEnabled
	default:
		return false
	}
}

func linkProbeStatusCodes(link model.Link) []int {
	codes := []int{}
	if link.ProbeStatusCodesJSON != "" {
		var parsed []int
		if err := unmarshalJSON(link.ProbeStatusCodesJSON, &parsed); err == nil {
			for _, code := range parsed {
				if code >= 100 && code <= 599 {
					codes = append(codes, code)
				}
			}
		}
	}
	sort.Ints(codes)
	return codes
}

func (s *Server) effectiveProbeStatusCodes(link model.Link) []int {
	codes := linkProbeStatusCodes(link)
	if len(codes) > 0 {
		return codes
	}
	return s.settingsSnapshot().DefaultProbeStatusCodes
}

func (s *Server) selectBaseTarget(ctx context.Context, link model.Link, country, ip string) (model.RedirectTarget, error) {
	targets := linkTargets(link)
	if len(targets) == 0 {
		return model.RedirectTarget{}, errors.New("link has no redirect targets")
	}
	mode := linkRoutingMode(link, len(targets))
	target := s.resolver.SelectWithProbe(
		linkutil.SelectionKey(link.Domain, link.Code),
		targets,
		mode,
		linkProbeEnabled(link, mode),
		time.Duration(linkProbeInterval(link))*time.Second,
		s.effectiveProbeStatusCodes(link),
		func(resolveCtx context.Context, candidate model.RedirectTarget) (string, error) {
			if candidate.Type == "plugin" {
				resolution, err := s.resolvePluginTarget(resolveCtx, candidate, link, country, ip)
				if err != nil {
					return "", err
				}
				return resolution.TargetURL, nil
			}
			return candidate.URL, nil
		},
	)
	if target.Type == "" && target.URL == "" && target.PluginID == "" {
		return model.RedirectTarget{}, errors.New("no redirect target is available")
	}
	return target, nil
}

func normalizeRedirectTarget(target model.RedirectTarget) model.RedirectTarget {
	target.Type = strings.ToLower(strings.TrimSpace(target.Type))
	if target.Type == "" {
		if strings.TrimSpace(target.PluginID) != "" && strings.TrimSpace(target.URL) == "" {
			target.Type = "plugin"
		} else {
			target.Type = "url"
		}
	}
	target.PluginID = strings.TrimSpace(target.PluginID)
	return target
}

func redirectTargetKey(target model.RedirectTarget) string {
	if target.Type == "plugin" {
		return "plugin:" + target.PluginID + ":" + plugin.ConfigHash(target.Config)
	}
	return "url:" + target.URL
}

func pluginTargetErrorMessage(err error) string {
	var pluginErr *plugin.Error
	if errors.As(err, &pluginErr) {
		return pluginErr.Message
	}
	return "plugin target is unavailable"
}

func (s *Server) resolvePluginTarget(ctx context.Context, target model.RedirectTarget, link model.Link, country, ip string) (plugin.Resolution, error) {
	if s.plugins == nil {
		return plugin.Resolution{}, errors.New("plugin service is unavailable")
	}
	linkContext := map[string]any{"link_code": link.Code}
	if link.Domain != "" {
		linkContext["host"] = link.Domain
	}
	if country != "" {
		linkContext["country_code"] = country
	}
	if ip != "" {
		linkContext["client_ip"] = ip
	}
	return s.plugins.ResolveTarget(ctx, target.PluginID, target.Config, linkContext)
}

func targetTypes(targets []model.RedirectTarget) []string {
	seen := make(map[string]struct{}, len(targets))
	result := make([]string, 0, len(targets))
	for _, target := range targets {
		if target.Type == "" {
			continue
		}
		if _, exists := seen[target.Type]; exists {
			continue
		}
		seen[target.Type] = struct{}{}
		result = append(result, target.Type)
	}
	return result
}

func targetPluginIDs(targets []model.RedirectTarget) []string {
	seen := make(map[string]struct{}, len(targets))
	result := make([]string, 0, len(targets))
	for _, target := range targets {
		if target.Type != "plugin" || target.PluginID == "" {
			continue
		}
		if _, exists := seen[target.PluginID]; exists {
			continue
		}
		seen[target.PluginID] = struct{}{}
		result = append(result, target.PluginID)
	}
	return result
}
