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

func TestValidateServeProductionRequiresHTTPSPublicURL(t *testing.T) {
	base := Config{DatabaseURL: "postgres://x", AdminUsername: "admin", AdminPassword: "güçlü-parola-123",
		SessionSecret: "0123456789abcdef0123456789abcdef", Env: "production"}
	for _, tc := range []struct {
		url string
		ok  bool
	}{{"", false}, {"http://boatbi.space", false}, {"https://boatbi.space", true}} {
		c := base
		c.PublicBaseURL = tc.url
		if err := c.ValidateServe(); (err == nil) != tc.ok {
			t.Errorf("PUBLIC_BASE_URL=%q: err=%v, geçerli olması beklenen=%v", tc.url, err, tc.ok)
		}
	}
	dev := base
	dev.Env = "development"
	if err := dev.ValidateServe(); err != nil {
		t.Errorf("geliştirme ortamında PUBLIC_BASE_URL zorunlu olmamalı: %v", err)
	}
}
