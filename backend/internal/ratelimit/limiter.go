package ratelimit

import (
	"math/rand"
	"sync"
	"time"
)

// Limiter provides multi-layer sliding-window rate limiting and circuit breaking.
type Limiter struct {
	mu       sync.Mutex
	windows  map[string]*windowState
	breakers map[string]*breakerState
}

type windowState struct {
	count       int
	windowStart time.Time
	blockedUntil time.Time
}

type breakerState struct {
	consecutiveFailures int
	openUntil           time.Time
}

// NewLimiter creates a thread-safe rate limiter and circuit breaker registry.
func NewLimiter() *Limiter {
	return &Limiter{
		windows:  make(map[string]*windowState),
		breakers: make(map[string]*breakerState),
	}
}

// Allow checks and increments a rate-limit bucket (e.g. "tenant:<id>", "account:<id>", "platform:youtube", "global:api").
func (l *Limiter) Allow(key string, limit int, window time.Duration, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.windows[key]
	if !ok {
		st = &windowState{windowStart: now}
		l.windows[key] = st
	}

	if now.Before(st.blockedUntil) {
		return false, st.blockedUntil.Sub(now)
	}

	if now.Sub(st.windowStart) >= window {
		st.count = 0
		st.windowStart = now
	}

	if st.count >= limit {
		retryAfter := window - now.Sub(st.windowStart)
		return false, retryAfter
	}

	st.count++
	return true, 0
}

// BlockUntil enforces an explicit Retry-After / HTTP 429 cooldown on a scope key.
func (l *Limiter) BlockUntil(key string, until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.windows[key]
	if !ok {
		st = &windowState{windowStart: time.Now().UTC()}
		l.windows[key] = st
	}
	if until.After(st.blockedUntil) {
		st.blockedUntil = until
	}
}

// IsCircuitOpen returns true if the circuit breaker for a provider/account is open.
func (l *Limiter) IsCircuitOpen(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.breakers[key]
	if !ok {
		return false
	}
	return now.Before(b.openUntil)
}

// RecordFailure increments failure count and opens the circuit after threshold consecutive failures.
func (l *Limiter) RecordFailure(key string, threshold int, cooldown time.Duration, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.breakers[key]
	if !ok {
		b = &breakerState{}
		l.breakers[key] = b
	}
	b.consecutiveFailures++
	if b.consecutiveFailures >= threshold {
		b.openUntil = now.Add(cooldown)
	}
}

// RecordSuccess resets the circuit breaker.
func (l *Limiter) RecordSuccess(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.breakers, key)
}

// BackoffWithJitter computes bounded exponential backoff with jitter.
func BackoffWithJitter(attempt int, base, maxDelay time.Duration) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	delay := base << uint(attempt)
	if delay > maxDelay || delay <= 0 {
		delay = maxDelay
	}
	jitter := time.Duration(rand.Int63n(int64(delay/4) + 1))
	return delay + jitter
}
