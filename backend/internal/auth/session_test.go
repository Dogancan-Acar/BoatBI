package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSessionLifecycleAndCredentials(t *testing.T) {
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	m := NewManager("0123456789abcdef0123456789abcdef", "admin", "s3cr3t-pass", true)
	m.SetClock(func() time.Time { return now })

	if !m.CheckCredentials("admin", "s3cr3t-pass") {
		t.Fatal("geçerli kimlik bilgileri kabul edilmeli")
	}
	if m.CheckCredentials("admin", "wrong") || m.CheckCredentials("other", "s3cr3t-pass") {
		t.Fatal("hatalı kimlik bilgileri reddedilmeli")
	}

	opID := uuid.New()
	token, err := m.Encode(m.NewSession(opID))
	if err != nil {
		t.Fatalf("encode hatası: %v", err)
	}
	got, err := m.Decode(token)
	if err != nil {
		t.Fatalf("decode hatası: %v", err)
	}
	if got.OperatorID != opID || got.Username != "admin" {
		t.Fatalf("beklenmeyen oturum: %+v", got)
	}

	// İmzası bozulmuş token reddedilmeli.
	if _, err := m.Decode(token + "x"); err == nil {
		t.Fatal("değiştirilmiş token reddedilmeli")
	}
	// Süresi dolmuş oturum reddedilmeli.
	m.SetClock(func() time.Time { return now.Add(SessionTTL + time.Second) })
	if _, err := m.Decode(token); err == nil {
		t.Fatal("süresi dolmuş oturum reddedilmeli")
	}

	cookie := m.Cookie(token)
	if !cookie.HttpOnly || !cookie.Secure || cookie.Name != CookieName {
		t.Fatalf("cookie güvenlik bayrakları hatalı: %+v", cookie)
	}
}
