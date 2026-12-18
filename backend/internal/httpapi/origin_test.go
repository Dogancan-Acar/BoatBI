package httpapi

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"tekneturu/backend/internal/config"
)

func TestOriginMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, proxyNet, _ := net.ParseCIDR("172.18.0.0/16")
	cases := []struct {
		name, host, origin, proxyProto string
		publicBaseURL                  string
		production, proxy, tls         bool
		want                           int
	}{
		{name: "explicit origins", host: "backend:8080", origin: "http://localhost:5173", want: 204},
		{name: "LAN through nginx", host: "192.168.10.50:8088", origin: "http://192.168.10.50:8088", proxyProto: "http", proxy: true, want: 204},
		{name: "HTTPS through nginx", host: "demo.example:443", origin: "https://demo.example", proxyProto: "https", proxy: true, want: 204},
		{name: "direct TLS", host: "demo.example", origin: "https://demo.example", tls: true, want: 204},
		{name: "configured local HTTPS tunnel", host: "demo.example", origin: "https://demo.example", publicBaseURL: "https://demo.example", proxyProto: "http", proxy: true, want: 204},
		{name: "tunnel must preserve Host", host: "localhost:8088", origin: "https://demo.example", publicBaseURL: "https://demo.example", proxyProto: "http", proxy: true, want: 403},
		{name: "untrusted forwarding header", host: "demo.example", origin: "https://demo.example", proxyProto: "https", want: 403},
		{name: "forwarding header with multiple values", host: "demo.example", origin: "https://demo.example", proxyProto: "https, http", proxy: true, want: 403},
		{name: "different scheme", host: "demo.example:8088", origin: "https://demo.example:8088", want: 403},
		{name: "different port", host: "demo.example:8088", origin: "http://demo.example:9999", want: 403},
		{name: "different host", host: "demo.example", origin: "http://other.example", want: 403},
		{name: "path in Origin", host: "demo.example", origin: "http://demo.example/", want: 403},
		{name: "credentials in Origin", host: "demo.example", origin: "http://evil@demo.example", want: 403},
		{name: "multiple origins", host: "demo.example", origin: "http://demo.example,http://other.example", want: 403},
		{name: "null origin", host: "demo.example", origin: "null", want: 403},
		{name: "missing origin", host: "demo.example", want: 403},
		{name: "production allowlist", host: "bootiq.example", origin: "https://bootiq.example", production: true, want: 204},
		{name: "production rejects unlisted same origin", host: "demo.example", origin: "https://demo.example", proxyProto: "https", proxy: true, production: true, want: 403},
		{name: "production public base is for QR only", host: "demo.example", origin: "https://demo.example", publicBaseURL: "https://demo.example", proxyProto: "https", proxy: true, production: true, want: 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{
				AllowedOrigins: []string{"http://localhost:5173", "https://bootiq.example"},
				PublicBaseURL:  tc.publicBaseURL,
			}
			if tc.production {
				cfg.Env = "production"
			}
			r := gin.New()
			r.Use(originGuard(cfg, []*net.IPNet{proxyNet}))
			ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
			r.GET("/x", ok)
			r.POST("/x", ok)
			req := httptest.NewRequest(http.MethodPost, "/x", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.proxy {
				req.RemoteAddr = "172.18.0.5:1024"
			}
			if tc.proxyProto != "" {
				req.Header.Set("X-Forwarded-Proto", tc.proxyProto)
			}
			if tc.tls {
				req.TLS = &tls.ConnectionState{}
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, tc.want, w.Body)
			}

			req.Method = http.MethodGet
			req.Header.Del("Origin")
			w = httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusNoContent {
				t.Fatalf("GET without Origin: status = %d", w.Code)
			}
		})
	}
}

func TestBookingBaseURL(t *testing.T) {
	_, proxyNet, _ := net.ParseCIDR("172.18.0.0/16")
	s := &server{proxyNets: []*net.IPNet{proxyNet}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/boats", nil)
	req.Host = "192.168.10.50:8088"
	if got := s.bookingBaseURL(req); got != "http://192.168.10.50:8088" {
		t.Fatalf("direct LAN URL = %q", got)
	}

	req.Host = "demo.example"
	req.RemoteAddr = "172.18.0.5:1024"
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := s.bookingBaseURL(req); got != "https://demo.example" {
		t.Fatalf("proxied HTTPS URL = %q", got)
	}

	req.Host = "demo.example/path"
	if got := s.bookingBaseURL(req); got != "" {
		t.Fatalf("invalid request host gave URL %q", got)
	}

	s.publicBaseURL = "http://192.168.10.50:8088"
	if got := s.bookingBaseURL(req); got != s.publicBaseURL {
		t.Fatalf("explicit public URL = %q", got)
	}
}
