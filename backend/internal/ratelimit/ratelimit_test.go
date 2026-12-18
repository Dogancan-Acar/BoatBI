package ratelimit

import (
	"testing"
	"time"
)

func TestLimiterWindowAndReset(t *testing.T) {
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	l := New(2, time.Minute)
	l.SetClock(func() time.Time { return now })

	if !l.Allow("1.2.3.4") || !l.Allow("1.2.3.4") {
		t.Fatal("ilk 2 istek kabul edilmeli")
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("3. istek limit nedeniyle reddedilmeli")
	}
	l.Reset("1.2.3.4")
	if !l.Allow("1.2.3.4") {
		t.Fatal("reset sonrası istek kabul edilmeli")
	}
	if !l.Allow("1.2.3.4") || l.Allow("1.2.3.4") {
		t.Fatal("pencere limiti yeniden uygulanmalı")
	}
	now = now.Add(time.Minute)
	if !l.Allow("1.2.3.4") {
		t.Fatal("yeni pencerede istek kabul edilmeli")
	}
}
