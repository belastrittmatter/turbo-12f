package db

import (
	"sync"
	"time"
)

type cacheEntry[V any] struct {
	v     V
	found bool
	at    time.Time
}

type cacheCall struct {
	done chan struct{}
}

// ReadCache holds the last answer to a read per key for a short while. Neon's free plan meters every byte a response
// carries, and one page render asks for the same few rows dozens of times, so a read worth caching goes through Load:
// an answer younger than the TTL is reused, and goroutines that find none or a stale one share a single database read.
// Whoever writes the row through the same process calls Drop; a write by another process shows within the TTL.
type ReadCache[V any] struct {
	mu       sync.Mutex
	m        map[string]cacheEntry[V]
	inflight map[string]*cacheCall
	drops    uint64
}

// CacheOf is the Client's ReadCache called name, made on first use and shared by every copy of the Client.
func CacheOf[V any](c *Client, name string) *ReadCache[V] {
	return c.Memo("readcache."+name, func() any { return new(ReadCache[V]) }).(*ReadCache[V])
}

// Load returns the cached answer for key if it is younger than ttl, else the one read returns. An error is never cached.
func (c *ReadCache[V]) Load(key string, ttl time.Duration, read func() (V, bool, error)) (V, bool, error) {
	for {
		c.mu.Lock()
		if e, ok := c.m[key]; ok && time.Since(e.at) < ttl {
			c.mu.Unlock()
			return e.v, e.found, nil
		}
		if call, busy := c.inflight[key]; busy {
			c.mu.Unlock()
			<-call.done
			continue
		}
		call := &cacheCall{done: make(chan struct{})}
		if c.inflight == nil {
			c.inflight = map[string]*cacheCall{}
		}
		c.inflight[key] = call
		drops := c.drops
		c.mu.Unlock()

		v, found, err := read()

		c.mu.Lock()
		delete(c.inflight, key)
		if err == nil && drops == c.drops {
			c.store(key, v, found)
		}
		c.mu.Unlock()
		close(call.done)
		return v, found, err
	}
}

// Put records an answer the caller just read or wrote, for Load to reuse.
func (c *ReadCache[V]) Put(key string, v V, found bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store(key, v, found)
}

// Drop forgets key, and any read in flight will not be kept.
func (c *ReadCache[V]) Drop(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, key)
	c.drops++
}

func (c *ReadCache[V]) store(key string, v V, found bool) {
	if c.m == nil {
		c.m = map[string]cacheEntry[V]{}
	}
	c.m[key] = cacheEntry[V]{v: v, found: found, at: time.Now()}
}
