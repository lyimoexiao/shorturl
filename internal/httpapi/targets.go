package httpapi

import (
	"sort"
	"strings"
	"time"

	"shorturl/internal/model"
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

func prepareLinkTargets(input linkRequest) ([]model.RedirectTarget, string, string, int, string) {
	rawTargets := input.Targets
	if len(rawTargets) == 0 {
		rawTargets = []model.RedirectTarget{{URL: input.DestinationURL, Weight: 1}}
	}
	if len(rawTargets) > maxRedirectTargets {
		return nil, "", "", 0, "too many redirect targets"
	}

	targets := make([]model.RedirectTarget, 0, len(rawTargets))
	seen := make(map[string]struct{}, len(rawTargets))
	for _, rawTarget := range rawTargets {
		targetURL := strings.TrimSpace(rawTarget.URL)
		if !validURL(targetURL) {
			return nil, "", "", 0, "target URLs must be valid http or https URLs"
		}
		weight := rawTarget.Weight
		if weight == 0 {
			weight = 1
		}
		if weight < 1 || weight > maxTargetWeight {
			return nil, "", "", 0, "target weights must be between 1 and 1000"
		}
		if _, exists := seen[targetURL]; exists {
			return nil, "", "", 0, "duplicate redirect target URLs are not allowed"
		}
		seen[targetURL] = struct{}{}
		targets = append(targets, model.RedirectTarget{URL: targetURL, Weight: weight})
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
		probeSeconds = defaultProbeSeconds
	}
	if probeSeconds < 1 || probeSeconds > maxProbeSeconds {
		return nil, "", "", 0, "probe_interval_seconds must be between 1 and 3600"
	}
	if mode != routingRoundRobin {
		for index := range targets {
			targets[index].Weight = 1
		}
	}
	return targets, targets[0].URL, mode, probeSeconds, ""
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
		targets = []model.RedirectTarget{{URL: link.DestinationURL, Weight: 1}}
	}
	for index := range targets {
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

func (s *Server) baseTarget(link model.Link) string {
	targets := linkTargets(link)
	mode := linkRoutingMode(link, len(targets))
	target := s.resolver.SelectWithProbe(
		link.Code,
		targets,
		mode,
		linkProbeEnabled(link, mode),
		time.Duration(linkProbeInterval(link))*time.Second,
		linkProbeStatusCodes(link),
	)
	if target == "" {
		return link.DestinationURL
	}
	return target
}
