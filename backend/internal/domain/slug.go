package domain

import (
	"strings"
	"unicode"
)

var turkishFold = map[rune]string{
	'ç': "c", 'Ç': "c", 'ğ': "g", 'Ğ': "g", 'ı': "i", 'İ': "i", 'I': "i",
	'ö': "o", 'Ö': "o", 'ş': "s", 'Ş': "s", 'ü': "u", 'Ü': "u",
	'â': "a", 'Â': "a", 'î': "i", 'Î': "i", 'û': "u", 'Û': "u",
}

// Slugify, tekne adından URL dostu kalıcı slug üretir. Türkçe karakterler sadeleşir.
func Slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range name {
		if s, ok := turkishFold[r]; ok {
			b.WriteString(s)
			dash = false
			continue
		}
		r = unicode.ToLower(r)
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	if s == "" {
		s = "tekne"
	}
	return s
}
