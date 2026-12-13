package tokencache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheSingleflight(t *testing.T) {
	c := New(WithClock(func() time.Time { return time.Unix(1000, 0) }))
	var calls atomic.Int64
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			tok, err := c.Get(t.Context(), "key", func(context.Context) (Token, error) {
				calls.Add(1)
				time.Sleep(10 * time.Millisecond)
				return Token{Value: "token", ExpiresAt: time.Unix(2000, 0)}, nil
			})
			if err != nil {
				t.Errorf("Get: %v", err)
				return
			}
			if tok.Value != "token" {
				t.Errorf("token = %q", tok.Value)
			}
		}()
	}
	close(start)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", calls.Load())
	}
}

func TestCacheExpiryAndInvalidate(t *testing.T) {
	now := time.Unix(1000, 0)
	c := New(WithClock(func() time.Time { return now }))
	var calls int
	refresh := func(context.Context) (Token, error) {
		calls++
		return Token{Value: "v" + string(rune('0'+calls)), ExpiresAt: now.Add(time.Minute)}, nil
	}
	tok, err := c.Get(t.Context(), "key", refresh)
	if err != nil || tok.Value != "v1" {
		t.Fatalf("first Get = %+v, %v", tok, err)
	}
	now = now.Add(2 * time.Minute)
	tok, err = c.Get(t.Context(), "key", refresh)
	if err != nil || tok.Value != "v2" {
		t.Fatalf("second Get = %+v, %v", tok, err)
	}
	c.Invalidate("key")
	tok, err = c.Get(t.Context(), "key", refresh)
	if err != nil || tok.Value != "v3" {
		t.Fatalf("after invalidate Get = %+v, %v", tok, err)
	}
}

func TestCacheRefreshErrorIsNotCached(t *testing.T) {
	c := New()
	sentinel := errors.New("refresh failed")
	if _, err := c.Get(t.Context(), "key", func(context.Context) (Token, error) {
		return Token{}, sentinel
	}); !errors.Is(err, sentinel) {
		t.Fatalf("error = %v", err)
	}
	tok, err := c.Get(t.Context(), "key", func(context.Context) (Token, error) {
		return Token{Value: "ok"}, nil
	})
	if err != nil || tok.Value != "ok" {
		t.Fatalf("retry Get = %+v, %v", tok, err)
	}
}

func TestCacheRefreshSkew(t *testing.T) {
	now := time.Unix(1000, 0)
	c := New(WithClock(func() time.Time { return now }), WithRefreshSkew(30*time.Second))
	calls := 0
	refresh := func(context.Context) (Token, error) {
		calls++
		return Token{Value: "v", ExpiresAt: now.Add(20 * time.Second)}, nil
	}
	if _, err := c.Get(t.Context(), "key", refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(t.Context(), "key", refresh); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 (inside refresh skew)", calls)
	}
}
