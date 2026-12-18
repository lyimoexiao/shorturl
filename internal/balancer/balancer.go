package balancer

import (
	"context"
	"net/http"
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
		client:   &http.Client{Timeout: timeout},
		timeout:  timeout,
		counters: make(map[string]uint64),
		health:   make(map[string]probeState),
		now:      time.Now,
	}
}

func (r *Resolver) Select(code string, targets []model.RedirectTarget, mode string, probeInterval time.Duration) string {
	if len(targets) == 0 {
		return ""
	}
	switch mode {
	case "round_robin":
		return r.roundRobin(code, targets)
	case "failover":
		return r.failover(targets, probeInterval)
	default:
		return targets[0].URL
	}
}

func (r *Resolver) Reset(code string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.counters, code)
}

func (r *Resolver) roundRobin(code string, targets []model.RedirectTarget) string {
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

func (r *Resolver) failover(targets []model.RedirectTarget, probeInterval time.Duration) string {
	if probeInterval <= 0 {
		probeInterval = 30 * time.Second
	}
	for _, target := range targets {
		if r.isHealthy(target.URL, probeInterval) {
			return target.URL
		}
	}
	return targets[0].URL
}

func (r *Resolver) isHealthy(targetURL string, probeInterval time.Duration) bool {
	r.mu.Lock()
	state, found := r.health[targetURL]
	r.mu.Unlock()
	if found && r.now().Sub(state.checkedAt) < probeInterval {
		return state.healthy
	}

	healthy := r.probe(targetURL)
	r.mu.Lock()
	r.health[targetURL] = probeState{healthy: healthy, checkedAt: r.now()}
	r.mu.Unlock()
	return healthy
}

func (r *Resolver) probe(targetURL string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	status, err := r.probeOnce(ctx, http.MethodHead, targetURL, false)
	if err == nil && status >= http.StatusOK && status < http.StatusBadRequest {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	if err == nil && status != http.StatusMethodNotAllowed && status != http.StatusForbidden && status != http.StatusNotImplemented {
		return false
	}

	status, err = r.probeOnce(ctx, http.MethodGet, targetURL, true)
	return err == nil && status >= http.StatusOK && status < http.StatusBadRequest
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
