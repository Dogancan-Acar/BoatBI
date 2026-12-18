// Package holidays, Türkiye resmi tatil günlerini (2025–2027) bilir. Dini bayram tarihleri
// sabit tablodan gelir; arife günleri dahil değildir.
package holidays

import "time"

var fixed = []struct {
	m time.Month
	d int
}{
	{time.January, 1}, {time.April, 23}, {time.May, 1}, {time.May, 19},
	{time.July, 15}, {time.August, 30}, {time.October, 29},
}

// Ramazan ve Kurban bayramı günleri.
var religious = map[int][][2]int{
	2025: {{3, 30}, {3, 31}, {4, 1}, {6, 6}, {6, 7}, {6, 8}, {6, 9}},
	2026: {{3, 20}, {3, 21}, {3, 22}, {5, 27}, {5, 28}, {5, 29}, {5, 30}},
	2027: {{3, 9}, {3, 10}, {3, 11}, {5, 16}, {5, 17}, {5, 18}, {5, 19}},
}

// IsHoliday, verilen takvim gününün resmi tatil olup olmadığını döndürür.
func IsHoliday(t time.Time) bool {
	for _, f := range fixed {
		if t.Month() == f.m && t.Day() == f.d {
			return true
		}
	}
	for _, md := range religious[t.Year()] {
		if int(t.Month()) == md[0] && t.Day() == md[1] {
			return true
		}
	}
	return false
}
