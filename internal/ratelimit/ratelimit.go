package ratelimit

import (
	"sync"
	"time"
)

type Limiter struct {
	per    int
	span   time.Duration
	mu     sync.Mutex
	recent map[string][]time.Time
	swept  time.Time
}

func New(per int, span time.Duration) *Limiter {
	return &Limiter{per: per, span: span, recent: map[string][]time.Time{}}
}

func (l *Limiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	if !l.room(key, now) {
		return false
	}
	l.record(key, now)
	return true
}

func AllowBoth(a *Limiter, aKey string, b *Limiter, bKey string, now time.Time) bool {
	a.mu.Lock()
	b.mu.Lock()
	defer b.mu.Unlock()
	defer a.mu.Unlock()
	a.sweep(now)
	b.sweep(now)
	if !a.room(aKey, now) || !b.room(bKey, now) {
		return false
	}
	a.record(aKey, now)
	b.record(bKey, now)
	return true
}

func (l *Limiter) room(key string, now time.Time) bool {
	return len(l.within(key, now)) < l.per
}

func (l *Limiter) record(key string, now time.Time) {
	l.recent[key] = append(l.within(key, now), now)
}

func (l *Limiter) within(key string, now time.Time) []time.Time {
	kept := []time.Time{}
	for _, t := range l.recent[key] {
		if now.Sub(t) < l.span {
			kept = append(kept, t)
		}
	}
	return kept
}

func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < l.span {
		return
	}
	for k, times := range l.recent {
		if now.Sub(times[len(times)-1]) >= l.span {
			delete(l.recent, k)
		}
	}
	l.swept = now
}
