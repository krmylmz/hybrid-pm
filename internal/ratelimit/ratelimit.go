// Package ratelimit counts events per key in fixed time windows, in memory.
//
// It is meant for abuse limits on unauthenticated endpoints (sign-in,
// sign-up, password reset). State lives in the process: limits are per
// server instance and reset on restart. That is enough for the single-server
// deployments we run now; several instances behind a load balancer each keep
// their own counters (see ADR 0007).
package ratelimit

import (
	"sync"
	"time"
)

// Limiter allows at most Limit events per key in each Window.
type Limiter struct {
	Limit  int
	Window time.Duration
	// Now is the clock; nil means time.Now. Tests override it.
	Now func() time.Time

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	count int
	reset time.Time // end of the current window
}

// New returns a limiter for limit events per window.
func New(limit int, window time.Duration) *Limiter {
	return &Limiter{Limit: limit, Window: window}
}

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// get returns the live bucket for key, or nil. Caller holds mu.
func (l *Limiter) get(key string, now time.Time) *bucket {
	b := l.buckets[key]
	if b != nil && !now.Before(b.reset) {
		delete(l.buckets, key)
		return nil
	}
	return b
}

// sweep drops expired buckets at most once per window so memory stays
// bounded by the keys seen in about one window. Caller holds mu.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < l.Window {
		return
	}
	l.lastSweep = now
	for k, b := range l.buckets {
		if !now.Before(b.reset) {
			delete(l.buckets, k)
		}
	}
}

// Check reports whether key may make another attempt, without counting one.
// When it may not, retryAfter says when the window ends.
func (l *Limiter) Check(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.get(key, now)
	if b == nil || b.count < l.Limit {
		return true, 0
	}
	return false, b.reset.Sub(now)
}

// Add counts one event for key.
func (l *Limiter) Add(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	if l.buckets == nil {
		l.buckets = map[string]*bucket{}
	}
	b := l.get(key, now)
	if b == nil {
		b = &bucket{reset: now.Add(l.Window)}
		l.buckets[key] = b
	}
	b.count++
}

// Allow counts one event for key and reports whether it was within the limit.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	if ok, retry := l.Check(key); !ok {
		return false, retry
	}
	l.Add(key)
	return true, 0
}

// Undo takes back one event for key, e.g. a reserved attempt that turned
// out not to count (a successful sign-in under a failures-only limit).
func (l *Limiter) Undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b := l.get(key, l.now()); b != nil && b.count > 0 {
		b.count--
	}
}

// Reset forgets key, e.g. after a successful sign-in.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

// Len returns the number of tracked keys (tests and metrics).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
