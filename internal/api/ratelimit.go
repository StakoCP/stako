// SPDX-License-Identifier: MIT
package api

import (
	"sync"
	"time"
)

type bucket struct {
	failures  int
	lockouts  int
	resetAt   time.Time
	lockedOut time.Time
	decayAt   time.Time
}

// RateLimiter tracks failed attempts per key (e.g. IP or username) with progressive exponential lockout.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	limit   int
	window  time.Duration
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		buckets: make(map[string]*bucket),
		limit:   limit,
		window:  window,
	}
}

func (rl *RateLimiter) Allow(key string) bool {
	ok, _ := rl.AllowWithRetry(key)
	return ok
}

// AllowWithRetry returns whether the key is allowed and, if blocked, the remaining lockout duration.
func (rl *RateLimiter) AllowWithRetry(key string) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	b, ok := rl.buckets[key]
	if !ok {
		return true, 0
	}
	if !b.lockedOut.IsZero() && now.Before(b.lockedOut) {
		return false, time.Until(b.lockedOut)
	}
	if now.After(b.decayAt) {
		delete(rl.buckets, key)
		return true, 0
	}
	if now.After(b.resetAt) {
		b.failures = 0
		b.lockedOut = time.Time{}
		b.resetAt = now.Add(rl.window)
		return true, 0
	}
	if b.failures >= rl.limit {
		return false, time.Until(b.lockedOut)
	}
	return true, 0
}

// RecordFailure increments failure count and applies progressive lockout (1x, 3x, 12x, 288x window, max 24h).
// Returns the resulting lockout count if a lockout was triggered (0 otherwise).
func (rl *RateLimiter) RecordFailure(key string) int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	b, ok := rl.buckets[key]
	if !ok || now.After(b.decayAt) {
		b = &bucket{
			resetAt: now.Add(rl.window),
			decayAt: now.Add(24 * time.Hour),
		}
		rl.buckets[key] = b
	} else if now.After(b.resetAt) && (b.lockedOut.IsZero() || !now.Before(b.lockedOut)) {
		b.failures = 0
		b.lockedOut = time.Time{}
		b.resetAt = now.Add(rl.window)
	}
	b.decayAt = now.Add(24 * time.Hour)
	b.failures++
	if b.failures >= rl.limit {
		b.lockouts++
		mult := time.Duration(1)
		switch b.lockouts {
		case 1:
			mult = 1
		case 2:
			mult = 3
		case 3:
			mult = 12
		default:
			mult = 288
		}
		dur := rl.window * mult
		if dur > 24*time.Hour {
			dur = 24 * time.Hour
		}
		b.lockedOut = now.Add(dur)
		b.resetAt = b.lockedOut
		return b.lockouts
	}
	return 0
}

func (rl *RateLimiter) Reset(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.buckets, key)
}

// AllowRequest enforces a fixed-window request rate limit (e.g. 300 req/min per IP)
// for general API flood protection, returning whether allowed and retry-after duration.
func (rl *RateLimiter) AllowRequest(key string) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	b, ok := rl.buckets[key]
	if !ok || now.After(b.resetAt) {
		rl.buckets[key] = &bucket{
			failures: 1,
			resetAt:  now.Add(rl.window),
		}
		return true, 0
	}
	b.failures++
	if b.failures > rl.limit {
		return false, time.Until(b.resetAt)
	}
	return true, 0
}
