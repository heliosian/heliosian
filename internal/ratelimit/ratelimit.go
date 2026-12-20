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
	kept := l.within(key, now)
	if len(kept) >= l.per {
		l.recent[key] = kept
		return false
	}
	l.recent[key] = append(kept, now)
	return true
}

// Open says whether Allow would take a call now, and keeps nothing for the key.
func (l *Limiter) Open(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.within(key, now)) < l.per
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
