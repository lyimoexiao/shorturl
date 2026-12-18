package cache

import (
	"container/list"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

type entry struct {
	key       string
	value     any
	expiresAt time.Time
	element   *list.Element
}

type EntryStatus struct {
	Key                 string    `json:"key"`
	ExpiresAt           time.Time `json:"expires_at"`
	TTLRemainingSeconds int       `json:"ttl_remaining_seconds"`
}

type Status struct {
	TTLSeconds int           `json:"ttl_seconds"`
	MaxEntries int           `json:"max_entries"`
	Entries    int           `json:"entries"`
	Hits       uint64        `json:"hits"`
	Misses     uint64        `json:"misses"`
	Sets       uint64        `json:"sets"`
	Deletes    uint64        `json:"deletes"`
	Expired    uint64        `json:"expired"`
	Evictions  uint64        `json:"evictions"`
	HitRate    float64       `json:"hit_rate"`
	Keys       []EntryStatus `json:"keys"`
}

type Cache struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	items      map[string]*entry
	order      *list.List
	hits       uint64
	misses     uint64
	sets       uint64
	deletes    uint64
	expired    uint64
	evictions  uint64
}

func New(ttl time.Duration) *Cache {
	return &Cache{ttl: ttl, items: make(map[string]*entry), order: list.New()}
}

func (c *Cache) SetDefaultTTL(ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ttl = ttl
}

func (c *Cache) SetMaxEntries(maxEntries int) {
	if maxEntries < 0 {
		maxEntries = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maxEntries = maxEntries
	c.enforceLimitLocked()
}

func (c *Cache) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.items[key]
	if !ok {
		c.misses++
		return nil, false
	}
	if time.Now().After(item.expiresAt) {
		c.removeEntryLocked(item)
		c.expired++
		c.misses++
		return nil, false
	}
	if item.element != nil {
		c.order.MoveToFront(item.element)
	}
	c.hits++
	return item.value, true
}

func (c *Cache) Set(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(key, value, c.ttl)
}

func (c *Cache) SetTTL(key string, value any, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(key, value, ttl)
}

func (c *Cache) setLocked(key string, value any, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	now := time.Now()
	if existing, ok := c.items[key]; ok {
		existing.value = value
		existing.expiresAt = now.Add(ttl)
		if existing.element != nil {
			c.order.MoveToFront(existing.element)
		}
	} else {
		item := &entry{key: key, value: value, expiresAt: now.Add(ttl)}
		item.element = c.order.PushFront(item)
		c.items[key] = item
	}
	c.sets++
	c.enforceLimitLocked()
}

func (c *Cache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if item, ok := c.items[key]; ok {
		c.removeEntryLocked(item)
		c.deletes++
	}
}

func (c *Cache) DeletePrefix(prefix string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	for key, item := range c.items {
		if strings.HasPrefix(key, prefix) {
			c.removeEntryLocked(item)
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
	c.items = make(map[string]*entry)
	c.order.Init()
	c.hits = 0
	c.misses = 0
	c.sets = 0
	c.deletes = 0
	c.expired = 0
	c.evictions = 0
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
		item := c.items[key]
		remaining := int(math.Ceil(item.expiresAt.Sub(now).Seconds()))
		if remaining < 0 {
			remaining = 0
		}
		entries = append(entries, EntryStatus{
			Key:                 key,
			ExpiresAt:           item.expiresAt,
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
		MaxEntries: c.maxEntries,
		Entries:    len(entries),
		Hits:       c.hits,
		Misses:     c.misses,
		Sets:       c.sets,
		Deletes:    c.deletes,
		Expired:    c.expired,
		Evictions:  c.evictions,
		HitRate:    hitRate,
		Keys:       entries,
	}
}

func (c *Cache) purgeExpiredLocked() {
	now := time.Now()
	for _, item := range c.items {
		if now.After(item.expiresAt) {
			c.removeEntryLocked(item)
			c.expired++
		}
	}
}

func (c *Cache) enforceLimitLocked() {
	if c.maxEntries <= 0 || len(c.items) <= c.maxEntries {
		return
	}
	c.purgeExpiredLocked()
	for len(c.items) > c.maxEntries {
		back := c.order.Back()
		if back == nil {
			break
		}
		item, ok := back.Value.(*entry)
		if !ok {
			c.order.Remove(back)
			continue
		}
		c.removeEntryLocked(item)
		c.evictions++
	}
}

func (c *Cache) removeEntryLocked(item *entry) {
	delete(c.items, item.key)
	if item.element != nil {
		c.order.Remove(item.element)
		item.element = nil
	}
}
