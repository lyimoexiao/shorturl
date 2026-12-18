package cache

import (
	"math"
	"sort"
	"sync"
	"time"
)

type item struct {
	value     any
	expiresAt time.Time
}

type EntryStatus struct {
	Key                 string    `json:"key"`
	ExpiresAt           time.Time `json:"expires_at"`
	TTLRemainingSeconds int       `json:"ttl_remaining_seconds"`
}

type Status struct {
	TTLSeconds int           `json:"ttl_seconds"`
	Entries    int           `json:"entries"`
	Hits       uint64        `json:"hits"`
	Misses     uint64        `json:"misses"`
	Sets       uint64        `json:"sets"`
	Deletes    uint64        `json:"deletes"`
	Expired    uint64        `json:"expired"`
	HitRate    float64       `json:"hit_rate"`
	Keys       []EntryStatus `json:"keys"`
}

type Cache struct {
	mu      sync.Mutex
	ttl     time.Duration
	items   map[string]item
	hits    uint64
	misses  uint64
	sets    uint64
	deletes uint64
	expired uint64
}

func New(ttl time.Duration) *Cache {
	return &Cache{ttl: ttl, items: make(map[string]item)}
}

func (c *Cache) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, ok := c.items[key]
	if !ok {
		c.misses++
		return nil, false
	}
	if time.Now().After(value.expiresAt) {
		delete(c.items, key)
		c.expired++
		c.misses++
		return nil, false
	}
	c.hits++
	return value.value, true
}

func (c *Cache) Set(key string, value any) {
	c.SetTTL(key, value, c.ttl)
}

func (c *Cache) SetTTL(key string, value any, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[key] = item{value: value, expiresAt: time.Now().Add(ttl)}
	c.sets++
}

func (c *Cache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; ok {
		delete(c.items, key)
		c.deletes++
	}
}

func (c *Cache) DeletePrefix(prefix string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	for key := range c.items {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(c.items, key)
			removed++
		}
	}
	if removed > 0 {
		c.deletes += uint64(removed)
	}
	return removed
}

func (c *Cache) Clear() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.purgeExpiredLocked()
	cleared := len(c.items)
	c.items = make(map[string]item)
	c.hits = 0
	c.misses = 0
	c.sets = 0
	c.deletes = 0
	c.expired = 0
	return cleared
}

func (c *Cache) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.purgeExpiredLocked()
	now := time.Now()
	keys := make([]string, 0, len(c.items))
	for key := range c.items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]EntryStatus, 0, len(keys))
	for _, key := range keys {
		entry := c.items[key]
		remaining := int(math.Ceil(entry.expiresAt.Sub(now).Seconds()))
		if remaining < 0 {
			remaining = 0
		}
		entries = append(entries, EntryStatus{
			Key:                 key,
			ExpiresAt:           entry.expiresAt,
			TTLRemainingSeconds: remaining,
		})
	}
	total := c.hits + c.misses
	hitRate := 0.0
	if total > 0 {
		hitRate = float64(c.hits) / float64(total)
	}
	return Status{
		TTLSeconds: int(c.ttl.Seconds()),
		Entries:    len(entries),
		Hits:       c.hits,
		Misses:     c.misses,
		Sets:       c.sets,
		Deletes:    c.deletes,
		Expired:    c.expired,
		HitRate:    hitRate,
		Keys:       entries,
	}
}

func (c *Cache) purgeExpiredLocked() {
	now := time.Now()
	for key, entry := range c.items {
		if now.After(entry.expiresAt) {
			delete(c.items, key)
			c.expired++
		}
	}
}
