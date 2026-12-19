// Package config, ortam değişkenlerinden uygulama ayarlarını okur.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // İmajda tzdata olmasa da Europe/Istanbul çözülebilsin.

	"tekneturu/backend/internal/dates"
)

type Config struct {
	Env            string
	Addr           string
	DatabaseURL    string
	TimezoneName   string
	Location       *time.Location
	DemoToday      string
	AdminUsername  string
	AdminPassword  string
	SessionSecret  string
	CookieSecure   bool
	AllowedOrigins []string
	TrustedProxies []string
	// PublicBaseURL, QR/rezervasyon bağlantılarının mutlak kökü (canlıda ör. https://boatbi.space).
	// Boşsa istek başlıklarından türetilir.
	PublicBaseURL string

	GeminiAPIKey  string
	GeminiModel   string
	GeminiTimeout time.Duration
	GeminiBaseURL string
	AIDailyLimit  int

	// İkinci demo işletmesinin (Kaya Denizcilik) admin hesabı; yalnız seed kullanır.
	// Parola boşsa hesap oluşturulmaz.
	Demo2AdminUsername string
	Demo2AdminPassword string
}

const (
	defaultGeminiModel   = "gemini-4-hydrogen"
	defaultGeminiBaseURL = "https://generativelanguage.googleapis.com/v1beta"
)

func Load() (Config, error) {
	c := Config{
		Env:           env("APP_ENV", "development"),
		Addr:          env("API_ADDR", ":8080"),
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		TimezoneName:  env("APP_TIMEZONE", "Europe/Istanbul"),
		DemoToday:     strings.TrimSpace(os.Getenv("DEMO_TODAY")),
		AdminUsername: env("ADMIN_USERNAME", "admin"),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
		SessionSecret: os.Getenv("SESSION_SECRET"),
		GeminiAPIKey:  strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		GeminiModel:   env("GEMINI_MODEL", defaultGeminiModel),
		GeminiBaseURL: strings.TrimRight(env("GEMINI_BASE_URL", defaultGeminiBaseURL), "/"),
	}

	c.Demo2AdminUsername = env("DEMO2_ADMIN_USERNAME", "kaya")
	c.Demo2AdminPassword = os.Getenv("DEMO2_ADMIN_PASSWORD")

	loc, err := time.LoadLocation(c.TimezoneName)
	if err != nil {
		return c, fmt.Errorf("APP_TIMEZONE geçersiz: %w", err)
	}
	c.Location = loc

	if c.DemoToday != "" {
		if _, err := dates.Parse(c.DemoToday); err != nil {
			return c, fmt.Errorf("DEMO_TODAY: %w", err)
		}
	}

	if c.CookieSecure, err = envBool("COOKIE_SECURE", c.Env == "production"); err != nil {
		return c, err
	}

	c.AllowedOrigins = splitList(env("ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:8088"))
	c.TrustedProxies = splitList(env("TRUSTED_PROXIES", "127.0.0.1/32,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"))
	if c.PublicBaseURL, err = ParsePublicBaseURL(os.Getenv("PUBLIC_BASE_URL")); err != nil {
		return c, err
	}

	timeoutSec, err := envInt("GEMINI_TIMEOUT_SECONDS", 20)
	if err != nil {
		return c, err
	}
	if timeoutSec < 1 || timeoutSec > 120 {
		return c, errors.New("GEMINI_TIMEOUT_SECONDS 1-120 arasında olmalı")
	}
	c.GeminiTimeout = time.Duration(timeoutSec) * time.Second

	if c.AIDailyLimit, err = envInt("AI_DAILY_LIMIT", 50); err != nil {
		return c, err
	}
	return c, nil
}

// ParsePublicBaseURL, PUBLIC_BASE_URL değerini doğrular ve sondaki "/" olmadan
// "scheme://host[:port]" biçiminde döndürür. Boş değer geçerlidir (özellik kapalı).
func ParsePublicBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	const msg = "PUBLIC_BASE_URL yol içermeyen mutlak bir http/https adresi olmalı (ör. https://boatbi.space)"
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.EscapedPath() != "" && u.EscapedPath() != "/") ||
		strings.ContainsAny(raw, "?#,") || strings.HasSuffix(u.Host, ":") {
		return "", errors.New(msg)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Host, ":"+u.Port()))
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New(msg)
		}
		if (u.Scheme != "http" || n != 80) && (u.Scheme != "https" || n != 443) {
			host += ":" + strconv.Itoa(n)
		}
	}
	return u.Scheme + "://" + host, nil
}

func (c Config) IsProduction() bool { return c.Env == "production" }

func (c Config) GeminiConfigured() bool { return c.GeminiAPIKey != "" && c.GeminiModel != "" }

// RequireDatabase, veritabanı kullanan tüm alt komutlar için kontrol.
func (c Config) RequireDatabase() error {
	if c.DatabaseURL == "" {
		return errors.New("DATABASE_URL tanımlı değil")
	}
	return nil
}

// ValidateServe, API sunucusunu başlatmadan önce güvenlik ayarlarını denetler.
func (c Config) ValidateServe() error {
	if err := c.RequireDatabase(); err != nil {
		return err
	}
	if c.AdminUsername == "" || c.AdminPassword == "" {
		return errors.New("ADMIN_USERNAME ve ADMIN_PASSWORD tanımlı olmalı")
	}
	if len(c.SessionSecret) < 32 {
		return errors.New("SESSION_SECRET en az 32 karakter olmalı")
	}
	if c.IsProduction() {
		if c.AdminPassword == "change-me" || len(c.AdminPassword) < 10 {
			return errors.New("production ortamında ADMIN_PASSWORD varsayılan olamaz ve en az 10 karakter olmalı")
		}
		if strings.Contains(c.SessionSecret, "change-me") {
			return errors.New("production ortamında SESSION_SECRET varsayılan değer olamaz")
		}
		// Basılı QR kodları bu adresi içerir; canlıda kalıcı https alan adı şart.
		if !strings.HasPrefix(c.PublicBaseURL, "https://") {
			return errors.New("production ortamında PUBLIC_BASE_URL sitenin https adresi olmalı (ör. https://boatbi.space)")
		}
	}
	return nil
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s true/false olmalı", key)
	}
	return b, nil
}

func envInt(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s tam sayı olmalı", key)
	}
	return n, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, strings.TrimRight(p, "/"))
		}
	}
	return out
}
