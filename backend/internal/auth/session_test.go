package auth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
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
	token, err := m.Encode(m.NewSession("admin", opID))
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

// admin_users hesaplarının oturumları da kabul edilmeli; ancak içerik imzasız değiştirilemez.
func TestSessionForOtherAdminCannotBeForged(t *testing.T) {
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	m := NewManager("0123456789abcdef0123456789abcdef", "admin", "s3cr3t-pass", true)
	m.SetClock(func() time.Time { return now })

	opA, opB := uuid.New(), uuid.New()
	token, err := m.Encode(m.NewSession("kaya", opB))
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Decode(token)
	if err != nil || got.Username != "kaya" || got.OperatorID != opB {
		t.Fatalf("başka admin oturumu kabul edilmeli: %+v %v", got, err)
	}

	// Yükteki işletme kimliği değiştirilip eski imza kullanılırsa reddedilmeli.
	payload, sig, _ := strings.Cut(token, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(payload)
	var s Session
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	s.OperatorID = opA
	b, _ := json.Marshal(s)
	forged := base64.RawURLEncoding.EncodeToString(b) + "." + sig
	if _, err := m.Decode(forged); err == nil {
		t.Fatal("işletme kimliği değiştirilmiş oturum reddedilmeli")
	}

	// Başka bir anahtarla imzalanmış oturum reddedilmeli.
	other := NewManager("ffffffffffffffffffffffffffffffff", "admin", "s3cr3t-pass", true)
	other.SetClock(func() time.Time { return now })
	foreign, _ := other.Encode(other.NewSession("kaya", opA))
	if _, err := m.Decode(foreign); err == nil {
		t.Fatal("farklı anahtarla imzalanmış oturum reddedilmeli")
	}

	// Kullanıcı adı veya işletmesi boş oturum reddedilmeli.
	for _, bad := range []Session{m.NewSession("", opA), m.NewSession("kaya", uuid.Nil)} {
		tok, _ := m.Encode(bad)
		if _, err := m.Decode(tok); err == nil {
			t.Fatalf("eksik oturum reddedilmeli: %+v", bad)
		}
	}
}

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("deniz-yildizi-2026")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$2") || strings.Contains(hash, "deniz-yildizi-2026") {
		t.Fatalf("bcrypt hash beklenirdi: %q", hash)
	}
	if !VerifyPassword(hash, "deniz-yildizi-2026") {
		t.Fatal("doğru parola kabul edilmeli")
	}
	if VerifyPassword(hash, "yanlis") || VerifyPassword(hash, "") {
		t.Fatal("yanlış parola reddedilmeli")
	}
	// Hesap yoksa (boş hash) sahte karşılaştırma yapılır ve her zaman reddedilir.
	if VerifyPassword("", "deniz-yildizi-2026") || VerifyPassword("", "") {
		t.Fatal("hesabı olmayan kullanıcı reddedilmeli")
	}
	if VerifyPassword(hash, "deniz-yildizi-2026"+strings.Repeat("x", 80)) {
		t.Fatal("72 bayttan uzun parola reddedilmeli")
	}
	if _, err := HashPassword(strings.Repeat("x", 73)); err == nil {
		t.Fatal("72 bayttan uzun parola hash'lenmemeli")
	}
}
