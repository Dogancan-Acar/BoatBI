package config

import "testing"

func TestParsePublicBaseURL(t *testing.T) {
	ok := map[string]string{
		"":                              "",
		"  ":                            "",
		"http://192.168.10.50:8088":      "http://192.168.10.50:8088",
		"http://192.168.10.50:8088/":     "http://192.168.10.50:8088",
		"https://ABC.trycloudflare.com": "https://abc.trycloudflare.com",
		" https://bootiq.example:443 ":  "https://bootiq.example",
		"http://[fd00::1]:8088":         "http://[fd00::1]:8088",
	}
	for in, want := range ok {
		got, err := ParsePublicBaseURL(in)
		if err != nil || got != want {
			t.Errorf("ParsePublicBaseURL(%q) = %q, %v; beklenen %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"192.168.10.50:8088",
		"ftp://example.com",
		"http://",
		"http://example.com/book",
		"http://example.com?x=1",
		"http://example.com?",
		"http://example.com#",
		"http://example.com:",
		"http://example.com/%2f",
		"http://example.com#a",
		"http://user:pw@example.com",
		"http://example.com:99999",
		"javascript:alert(1)",
	} {
		if got, err := ParsePublicBaseURL(in); err == nil {
			t.Errorf("ParsePublicBaseURL(%q) = %q, hata bekleniyordu", in, got)
		}
	}
}
