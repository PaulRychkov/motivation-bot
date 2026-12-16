package foodphoto

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
)

type Cache interface {
	Get(key string) (string, bool)
	Put(key, text string)
}

func cacheKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

type MemoryCache struct {
	mu      sync.Mutex
	entries map[string]string
	order   []string
	Limit   int
}

func (c *MemoryCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	text, ok := c.entries[key]
	return text, ok
}

func (c *MemoryCache) Put(key, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]string{}
	}
	if _, known := c.entries[key]; !known {
		c.order = append(c.order, key)
	}
	c.entries[key] = text
	for c.Limit > 0 && len(c.order) > c.Limit {
		delete(c.entries, c.order[0])
		c.order = c.order[1:]
	}
}
