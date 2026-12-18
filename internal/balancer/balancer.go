package balancer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
)

type TargetURLResolver func(ctx context.Context, target model.RedirectTarget) (string, error)

type probeState struct {
	healthy   bool
	checkedAt time.Time
}

type Resolver struct {
	mu           sync.Mutex
	client       *http.Client
	timeoutNanos atomic.Int64
	counters     map[string]uint64
	health       map[string]probeState
	now          func() time.Time
}

func New() *Resolver {
	resolver := &Resolver{
		client: &http.Client{
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		counters: make(map[string]uint64),
		health:   make(map[string]probeState),
		now:      time.Now,
	}
	resolver.timeoutNanos.Store(int64(2 * time.Second))
	return resolver
}

func (r *Resolver) SetTimeout(timeout time.Duration) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	r.timeoutNanos.Store(int64(timeout))
}

func (r *Resolver) Timeout() time.Duration {
	return time.Duration(r.timeoutNanos.Load())
}

func (r *Resolver) Select(code string, targets []model.RedirectTarget, mode string, probeInterval time.Duration, healthyStatusCodes []int) model.RedirectTarget {
	return r.SelectWithProbe(code, targets, mode, mode == "failover", probeInterval, healthyStatusCodes, nil)
}

func (r *Resolver) SelectWithProbe(code string, targets []model.RedirectTarget, mode string, probeEnabled bool, probeInterval time.Duration, healthyStatusCodes []int, resolve TargetURLResolver) model.RedirectTarget {
	if len(targets) == 0 {
		return model.RedirectTarget{}
	}
	switch mode {
	case "round_robin":
		return r.roundRobin(code, targets, probeEnabled, probeInterval, healthyStatusCodes, resolve)
	case "failover":
		return r.failover(code, targets, probeInterval, healthyStatusCodes, resolve)
	default:
		return targets[0]
	}
}

func (r *Resolver) Reset(code string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.counters, code)
	prefix := code + "|"
	for key := range r.health {
		if strings.HasPrefix(key, prefix) {
			delete(r.health, key)
		}
	}
}

func (r *Resolver) ResetAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counters = make(map[string]uint64)
	r.health = make(map[string]probeState)
}

func (r *Resolver) roundRobin(code string, targets []model.RedirectTarget, probeEnabled bool, probeInterval time.Duration, healthyStatusCodes []int, resolve TargetURLResolver) model.RedirectTarget {
	if probeEnabled {
		if healthy := r.healthyTargets(code, targets, probeInterval, healthyStatusCodes, resolve); len(healthy) > 0 {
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
		return targets[0]
	}

	r.mu.Lock()
	cursor := r.counters[code]
	r.counters[code] = cursor + 1
	r.mu.Unlock()

	position := int(cursor % uint64(totalWeight))
	for index, weight := range weights {
		if position < weight {
			return targets[index]
		}
		position -= weight
	}
	return targets[0]
}

func (r *Resolver) healthyTargets(code string, targets []model.RedirectTarget, probeInterval time.Duration, healthyStatusCodes []int, resolve TargetURLResolver) []model.RedirectTarget {
	if probeInterval <= 0 {
		probeInterval = 30 * time.Second
	}
	healthy := make([]bool, len(targets))
	var waitGroup sync.WaitGroup
	for index, target := range targets {
		waitGroup.Add(1)
		go func(index int, target model.RedirectTarget) {
			defer waitGroup.Done()
			healthy[index] = r.isHealthy(code, target, probeInterval, healthyStatusCodes, resolve)
		}(index, target)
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

func (r *Resolver) failover(code string, targets []model.RedirectTarget, probeInterval time.Duration, healthyStatusCodes []int, resolve TargetURLResolver) model.RedirectTarget {
	if probeInterval <= 0 {
		probeInterval = 30 * time.Second
	}
	for _, target := range targets {
		if r.isHealthy(code, target, probeInterval, healthyStatusCodes, resolve) {
			return target
		}
	}
	return targets[0]
}

func (r *Resolver) isHealthy(code string, target model.RedirectTarget, probeInterval time.Duration, healthyStatusCodes []int, resolve TargetURLResolver) bool {
	key := healthCacheKey(code, target, healthyStatusCodes)
	r.mu.Lock()
	state, found := r.health[key]
	r.mu.Unlock()
	if found && r.now().Sub(state.checkedAt) < probeInterval {
		return state.healthy
	}

	healthy := r.probeTarget(target, healthyStatusCodes, resolve)
	r.mu.Lock()
	r.health[key] = probeState{healthy: healthy, checkedAt: r.now()}
	r.mu.Unlock()
	return healthy
}

func (r *Resolver) probeTarget(target model.RedirectTarget, healthyStatusCodes []int, resolve TargetURLResolver) bool {
	ctx, cancel := context.WithTimeout(context.Background(), r.Timeout()*2)
	defer cancel()
	targetURL, err := r.resolveProbeURL(ctx, target, resolve)
	if err != nil {
		return false
	}
	return r.probeWithContext(ctx, targetURL, healthyStatusCodes)
}

func (r *Resolver) resolveProbeURL(ctx context.Context, target model.RedirectTarget, resolve TargetURLResolver) (string, error) {
	targetType := strings.ToLower(strings.TrimSpace(target.Type))
	if targetType == "" || targetType == "url" {
		if target.URL == "" {
			return "", fmt.Errorf("target URL is empty")
		}
		return target.URL, nil
	}
	if targetType != "plugin" {
		return "", fmt.Errorf("unsupported target type %q", target.Type)
	}
	if resolve == nil {
		return "", fmt.Errorf("plugin target resolver is unavailable")
	}
	resolved, err := resolve(ctx, target)
	if err != nil {
		return "", err
	}
	if resolved == "" {
		return "", fmt.Errorf("plugin target returned an empty URL")
	}
	return resolved, nil
}

func (r *Resolver) probe(targetURL string, healthyStatusCodes []int) bool {
	ctx, cancel := context.WithTimeout(context.Background(), r.Timeout())
	defer cancel()
	return r.probeWithContext(ctx, targetURL, healthyStatusCodes)
}

func (r *Resolver) probeWithContext(ctx context.Context, targetURL string, healthyStatusCodes []int) bool {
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

func healthCacheKey(code string, target model.RedirectTarget, healthyStatusCodes []int) string {
	targetKey := targetHealthKey(target)
	prefix := code + "|" + targetKey + "|"
	if len(healthyStatusCodes) == 0 {
		return prefix + "default"
	}
	sortedCodes := append([]int(nil), healthyStatusCodes...)
	sort.Ints(sortedCodes)
	values := make([]string, len(sortedCodes))
	for index, code := range sortedCodes {
		values[index] = strconv.Itoa(code)
	}
	return prefix + strings.Join(values, ",")
}

func targetHealthKey(target model.RedirectTarget) string {
	switch strings.ToLower(strings.TrimSpace(target.Type)) {
	case "plugin":
		encoded, _ := json.Marshal(target.Config)
		sum := sha256.Sum256(encoded)
		return "plugin:" + target.PluginID + ":" + hex.EncodeToString(sum[:])
	default:
		return "url:" + target.URL
	}
}

func (r *Resolver) probeOnce(ctx context.Context, method, targetURL string, partial bool) (int, error) {
	requestCtx, cancel := context.WithTimeout(ctx, r.Timeout())
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, method, targetURL, nil)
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
