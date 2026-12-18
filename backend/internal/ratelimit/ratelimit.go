// Package ratelimit, tek instance MVP için bellek içi sabit pencere limitleyicisidir.
package ratelimit

import (
	"sync"
	"time"
)

type window struct {
	start time.Time
	count int
}

type Limiter struct {
	mu      sync.Mutex
	limit   int
	period  time.Duration
	windows map[string]*window
	now     func() time.Time
	lastGC  time.Time
}

// New, her anahtar için period başına en fazla limit isteğe izin verir.
func New(limit int, period time.Duration) *Limiter {
	return &Limiter{limit: limit, period: period, windows: map[string]*window{}, now: time.Now}
}

// SetClock testler için.
func (l *Limiter) SetClock(now func() time.Time) { l.now = now }

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastGC) > l.period {
		for k, w := range l.windows {
			if now.Sub(w.start) >= l.period {
				delete(l.windows, k)
			}
		}
		l.lastGC = now
	}
	w := l.windows[key]
	if w == nil || now.Sub(w.start) >= l.period {
		l.windows[key] = &window{start: now, count: 1}
		return true
	}
	if w.count >= l.limit {
		return false
	}
	w.count++
	return true
}

// Reset, anahtarın sayacını sıfırlar (ör. başarılı girişten sonra).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	delete(l.windows, key)
	l.mu.Unlock()
}
