// Package tokencache keeps short-lived reissuable tokens in memory and
// deduplicates concurrent refreshes with singleflight.
package tokencache

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Token is a cached credential value and its expiry.
type Token struct {
	Value     string
	ExpiresAt time.Time
}

// Cache is a concurrency-safe in-memory token cache.
type Cache struct {
	mu      sync.Mutex
	entries map[string]Token
	group   singleflight.Group
	now     func() time.Time
	skew    time.Duration
}

// Option configures a Cache.
type Option func(*Cache)

// WithClock overrides the clock (used by tests).
func WithClock(now func() time.Time) Option { return func(c *Cache) { c.now = now } }

// WithRefreshSkew refreshes tokens that expire within d.
func WithRefreshSkew(d time.Duration) Option { return func(c *Cache) { c.skew = d } }

// New creates an empty in-memory cache.
func New(opts ...Option) *Cache {
	c := &Cache{
		entries: map[string]Token{},
		now:     time.Now,
		skew:    30 * time.Second,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Get returns a cached token or calls refresh exactly once across concurrent
// callers for the same key.
func (c *Cache) Get(ctx context.Context, key string, refresh func(context.Context) (Token, error)) (Token, error) {
	if tok, ok := c.load(key); ok {
		return tok, nil
	}
	value, err, _ := c.group.Do(key, func() (any, error) {
		if tok, ok := c.load(key); ok {
			return tok, nil
		}
		tok, err := refresh(ctx)
		if err != nil {
			return nil, err
		}
		c.store(key, tok)
		return tok, nil
	})
	if err != nil {
		return Token{}, err
	}
	return value.(Token), nil
}

// Invalidate removes key from the cache.
func (c *Cache) Invalidate(key string) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

func (c *Cache) load(key string) (Token, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tok, ok := c.entries[key]
	if !ok {
		return Token{}, false
	}
	if !tok.ExpiresAt.IsZero() && !c.now().Add(c.skew).Before(tok.ExpiresAt) {
		delete(c.entries, key)
		return Token{}, false
	}
	return tok, true
}

func (c *Cache) store(key string, tok Token) {
	c.mu.Lock()
	c.entries[key] = tok
	c.mu.Unlock()
}
