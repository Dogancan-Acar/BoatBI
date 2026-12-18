package httpapi

import (
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/config"
)

func originGuard(cfg config.Config, proxyNets []*net.IPNet) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := c.Request
		if req.Method != http.MethodGet && req.Method != http.MethodHead &&
			!originAllowed(req, cfg, proxyNets) {
			writeAppErr(c, apperr.New(403, "forbidden_origin", "Bu kaynaktan işlem yapılamaz.", nil))
			return
		}
		c.Next()
	}
}

func originAllowed(req *http.Request, cfg config.Config, proxyNets []*net.IPNet) bool {
	values := req.Header.Values("Origin")
	if len(values) != 1 {
		return false
	}
	origin := values[0]
	valid := parseOrigin(origin)
	if valid == "" {
		return false
	}
	if slices.Contains(cfg.AllowedOrigins, origin) {
		return true
	}
	if cfg.IsProduction() {
		return false
	}

	request := requestOrigin(req, proxyNets)
	if valid == request {
		return true
	}
	// An explicitly configured local tunnel can terminate TLS before Nginx.
	// It must still preserve the public Host, including any non-default port.
	if valid == cfg.PublicBaseURL && trustedProxy(req, proxyNets) {
		scheme, _, _ := strings.Cut(valid, "://")
		return valid == parseOrigin(scheme+"://"+req.Host)
	}
	return false
}

func parseOrigin(value string) string {
	_, authority, ok := strings.Cut(value, "://")
	if !ok || strings.ContainsAny(authority, "/?#,") || strings.TrimSpace(value) != value {
		return ""
	}
	origin, _ := config.ParsePublicBaseURL(value)
	return origin
}

func requestOrigin(req *http.Request, proxyNets []*net.IPNet) string {
	scheme := "http"
	if req.TLS != nil {
		scheme = "https"
	} else if proto := req.Header.Values("X-Forwarded-Proto"); len(proto) == 1 &&
		proto[0] == "https" && trustedProxy(req, proxyNets) {
		// Both bundled Nginx configs replace this header with their own scheme.
		scheme = "https"
	}
	return parseOrigin(scheme + "://" + req.Host)
}

func trustedProxy(req *http.Request, proxyNets []*net.IPNet) bool {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return slices.ContainsFunc(proxyNets, func(network *net.IPNet) bool { return network.Contains(ip) })
}

func (s *server) bookingBaseURL(req *http.Request) string {
	if s.publicBaseURL != "" {
		return s.publicBaseURL
	}
	return requestOrigin(req, s.proxyNets)
}
