// Package dates, Europe/Istanbul gününe göre takvim tarihleri ile çalışır.
// Tüm takvim tarihleri UTC gece yarısındaki time.Time değerleri olarak temsil edilir.
package dates

import (
	"fmt"
	"time"
)

const Layout = "2006-01-02"

// Parse, "YYYY-MM-DD" metnini UTC gece yarısı tarihine çevirir.
func Parse(s string) (time.Time, error) {
	t, err := time.Parse(Layout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("geçersiz tarih %q: YYYY-AA-GG bekleniyor", s)
	}
	return t, nil
}

func Format(t time.Time) string { return t.Format(Layout) }

// Date, verilen anın takvim gününü UTC gece yarısı olarak döndürür.
func Date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// Truncate, bir anı verilen saat dilimindeki takvim gününe indirger.
func Truncate(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return Date(l.Year(), l.Month(), l.Day())
}

func AddDays(t time.Time, n int) time.Time { return t.AddDate(0, 0, n) }

const (
	Weekday = "weekday"
	Weekend = "weekend"
)

// DayType, cumartesi/pazar için "weekend", diğer günler için "weekday" döndürür.
func DayType(t time.Time) string {
	switch t.Weekday() {
	case time.Saturday, time.Sunday:
		return Weekend
	default:
		return Weekday
	}
}

// Fethiye tur sezonları: yüksek (Haziran–Eylül), ara (Mayıs, Ekim), düşük (diğer aylar).
const (
	SeasonLow  = "low"
	SeasonMid  = "mid"
	SeasonHigh = "high"
)

// Season, tarihin düştüğü tur sezonunu döndürür.
func Season(t time.Time) string {
	switch t.Month() {
	case time.June, time.July, time.August, time.September:
		return SeasonHigh
	case time.May, time.October:
		return SeasonMid
	default:
		return SeasonLow
	}
}

// SeasonLabel, sezonun Türkçe adını döndürür.
func SeasonLabel(s string) string {
	switch s {
	case SeasonHigh:
		return "Yüksek sezon"
	case SeasonMid:
		return "Ara sezon"
	default:
		return "Düşük sezon"
	}
}

// MonthKey, "YYYY-MM" döndürür.
func MonthKey(t time.Time) string { return t.Format("2006-01") }

// Clock, uygulamanın "bugün" kavramını sağlar; DEMO_TODAY ile sabitlenebilir.
type Clock struct {
	loc   *time.Location
	fixed *time.Time
	now   func() time.Time
}

func NewClock(loc *time.Location, demoToday string) (*Clock, error) {
	if loc == nil {
		loc = time.UTC
	}
	c := &Clock{loc: loc, now: time.Now}
	if demoToday != "" {
		d, err := Parse(demoToday)
		if err != nil {
			return nil, fmt.Errorf("DEMO_TODAY: %w", err)
		}
		c.fixed = &d
	}
	return c, nil
}

// FixedClock testler için sabit günlü saat üretir.
func FixedClock(today time.Time) *Clock {
	d := Date(today.Year(), today.Month(), today.Day())
	return &Clock{loc: time.UTC, fixed: &d, now: time.Now}
}

func (c *Clock) Location() *time.Location { return c.loc }

// Today, uygulama saat dilimindeki bugünün tarihini döndürür.
func (c *Clock) Today() time.Time {
	if c.fixed != nil {
		return *c.fixed
	}
	return Truncate(c.now(), c.loc)
}
