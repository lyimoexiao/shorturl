package balancer

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"shorturl/internal/model"
)

type probeState struct {
	healthy   bool
	checkedAt time.Time
}

type Resolver struct {
	mu       sync.Mutex
	client   *http.Client
	timeout  time.Duration
	counters map[string]uint64
	health   map[string]probeState
	now      func() time.Time
}

func New() *Resolver {
	timeout := 2 * time.Second
	return &Resolver{
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		timeout:  timeout,
		counters: make(map[string]uint64),
		health:   make(map[string]probeState),
		now:      time.Now,
	}
}

func (r *Resolver) Select(code string, targets []model.RedirectTarget, mode string, probeInterval time.Duration, healthyStatusCodes []int) string {
	return r.SelectWithProbe(code, targets, mode, mode == "failover", probeInterval, healthyStatusCodes)
}

func (r *Resolver) SelectWithProbe(code string, targets []model.RedirectTarget, mode string, probeEnabled bool, probeInterval time.Duration, healthyStatusCodes []int) string {
	if len(targets) == 0 {
		return ""
	}
	switch mode {
	case "round_robin":
		return r.roundRobin(code, targets, probeEnabled, probeInterval, healthyStatusCodes)
	case "failover":
		return r.failover(targets, probeInterval, healthyStatusCodes)
	default:
		return targets[0].URL
	}
}

func (r *Resolver) Reset(code string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.counters, code)
}

func (r *Resolver) roundRobin(code string, targets []model.RedirectTarget, probeEnabled bool, probeInterval time.Duration, healthyStatusCodes []int) string {
	if probeEnabled {
		if healthy := r.healthyTargets(targets, probeInterval, healthyStatusCodes); len(healthy) > 0 {
			targets = healthy
		}
	}
	totalWeight := 0
	weights := make([]int, len(targets))
	for index, target := range targets {
		weight := target.Weight
		if weight < 1 {
			weight = 1
		}
		weights[index] = weight
		totalWeight += weight
	}
	if totalWeight <= 0 {
		return targets[0].URL
	}

	r.mu.Lock()
	cursor := r.counters[code]
	r.counters[code] = cursor + 1
	r.mu.Unlock()

	position := int(cursor % uint64(totalWeight))
	for index, weight := range weights {
		if position < weight {
			return targets[index].URL
		}
		position -= weight
	}
	return targets[0].URL
}

func (r *Resolver) healthyTargets(targets []model.RedirectTarget, probeInterval time.Duration, healthyStatusCodes []int) []model.RedirectTarget {
	if probeInterval <= 0 {
		probeInterval = 30 * time.Second
	}
	healthy := make([]bool, len(targets))
	var waitGroup sync.WaitGroup
	for index, target := range targets {
		waitGroup.Add(1)
		go func(index int, targetURL string) {
			defer waitGroup.Done()
			healthy[index] = r.isHealthy(targetURL, probeInterval, healthyStatusCodes)
		}(index, target.URL)
	}
	waitGroup.Wait()

	result := make([]model.RedirectTarget, 0, len(targets))
	for index, target := range targets {
		if healthy[index] {
			result = append(result, target)
		}
	}
	return result
}

func (r *Resolver) failover(targets []model.RedirectTarget, probeInterval time.Duration, healthyStatusCodes []int) string {
	if probeInterval <= 0 {
		probeInterval = 30 * time.Second
	}
	for _, target := range targets {
		if r.isHealthy(target.URL, probeInterval, healthyStatusCodes) {
			return target.URL
		}
	}
	return targets[0].URL
}

func (r *Resolver) isHealthy(targetURL string, probeInterval time.Duration, healthyStatusCodes []int) bool {
	key := healthCacheKey(targetURL, healthyStatusCodes)
	r.mu.Lock()
	state, found := r.health[key]
	r.mu.Unlock()
	if found && r.now().Sub(state.checkedAt) < probeInterval {
		return state.healthy
	}

	healthy := r.probe(targetURL, healthyStatusCodes)
	r.mu.Lock()
	r.health[key] = probeState{healthy: healthy, checkedAt: r.now()}
	r.mu.Unlock()
	return healthy
}

func (r *Resolver) probe(targetURL string, healthyStatusCodes []int) bool {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	status, err := r.probeOnce(ctx, http.MethodHead, targetURL, false)
	if err == nil && statusAllowed(status, healthyStatusCodes) {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	if err == nil && status != http.StatusMethodNotAllowed && status != http.StatusForbidden && status != http.StatusNotImplemented {
		return false
	}

	status, err = r.probeOnce(ctx, http.MethodGet, targetURL, true)
	return err == nil && statusAllowed(status, healthyStatusCodes)
}

func statusAllowed(status int, healthyStatusCodes []int) bool {
	if len(healthyStatusCodes) == 0 {
		return status >= http.StatusOK && status < http.StatusBadRequest
	}
	for _, code := range healthyStatusCodes {
		if status == code {
			return true
		}
	}
	return false
}

func healthCacheKey(targetURL string, healthyStatusCodes []int) string {
	if len(healthyStatusCodes) == 0 {
		return targetURL + "|default"
	}
	sortedCodes := append([]int(nil), healthyStatusCodes...)
	sort.Ints(sortedCodes)
	values := make([]string, len(sortedCodes))
	for index, code := range sortedCodes {
		values[index] = strconv.Itoa(code)
	}
	return targetURL + "|" + strings.Join(values, ",")
}

func (r *Resolver) probeOnce(ctx context.Context, method, targetURL string, partial bool) (int, error) {
	request, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("User-Agent", "ShortURL-HealthProbe/1.0")
	if partial {
		request.Header.Set("Range", "bytes=0-0")
	}
	response, err := r.client.Do(request)
	if err != nil {
		return 0, err
	}
	_ = response.Body.Close()
	return response.StatusCode, nil
}
