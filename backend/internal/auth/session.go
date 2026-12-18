// Package auth, admin oturumları için HMAC imzalı, durum tutmayan cookie oturumu sağlar.
// Oturum yalnız sunucunun SESSION_SECRET'i ile imzalanabilir; kullanıcı adı ve işletme
// kimliği imzanın kapsamındadır.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	CookieName = "tt_session"
	SessionTTL = 12 * time.Hour
)

type Session struct {
	Username   string    `json:"u"`
	OperatorID uuid.UUID `json:"o"`
	ExpiresAt  int64     `json:"e"`
}

type Manager struct {
	secret   []byte
	secure   bool
	username string
	password string
	now      func() time.Time
}

func NewManager(secret, username, password string, secureCookie bool) *Manager {
	return &Manager{secret: []byte(secret), secure: secureCookie, username: username, password: password, now: time.Now}
}

// SetClock testler için.
func (m *Manager) SetClock(now func() time.Time) { m.now = now }

// IsConfiguredUsername, ortam değişkenindeki demo admin kullanıcı adını karşılaştırır.
func (m *Manager) IsConfiguredUsername(username string) bool {
	got := sha256.Sum256([]byte(username))
	want := sha256.Sum256([]byte(m.username))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// CheckCredentials, ortam değişkenindeki demo admin için sabit zamanlı karşılaştırma yapar.
func (m *Manager) CheckCredentials(username, password string) bool {
	userOK := m.IsConfiguredUsername(username)
	got := sha256.Sum256([]byte(password))
	want := sha256.Sum256([]byte(m.password))
	passOK := subtle.ConstantTimeCompare(got[:], want[:]) == 1
	return userOK && passOK && m.password != ""
}

func (m *Manager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Encode, oturumu "payload.imza" biçiminde kodlar.
func (m *Manager) Encode(s Session) (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(b)
	return payload + "." + m.sign(payload), nil
}

var ErrInvalidSession = errors.New("geçersiz oturum")

func (m *Manager) Decode(token string) (Session, error) {
	var s Session
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sig == "" {
		return s, ErrInvalidSession
	}
	if !hmac.Equal([]byte(sig), []byte(m.sign(payload))) {
		return s, ErrInvalidSession
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return s, ErrInvalidSession
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, ErrInvalidSession
	}
	// Kullanıcı adı herhangi bir admin hesabı olabilir; içerik imzayla korunduğu için
	// yalnız süre ve işletme kimliği denetlenir.
	if s.Username == "" || m.now().Unix() >= s.ExpiresAt || s.OperatorID == uuid.Nil {
		return s, ErrInvalidSession
	}
	return s, nil
}

// NewSession, verilen admin kullanıcısı ve işletme için oturum oluşturur.
func (m *Manager) NewSession(username string, operatorID uuid.UUID) Session {
	return Session{Username: username, OperatorID: operatorID, ExpiresAt: m.now().Add(SessionTTL).Unix()}
}

// Cookie, oturum cookie'sini üretir (httpOnly, SameSite=Lax).
func (m *Manager) Cookie(token string) *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: token, Path: "/", HttpOnly: true, Secure: m.secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(SessionTTL.Seconds()),
	}
}

func (m *Manager) ClearCookie() *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: m.secure,
		SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(0, 0),
	}
}
