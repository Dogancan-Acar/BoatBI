package auth

import (
	"crypto/rand"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// PasswordCost, admin_users parolaları için bcrypt maliyeti.
const PasswordCost = bcrypt.DefaultCost

// HashPassword, parolayı bcrypt ile hash'ler (72 bayttan uzun parolalar reddedilir).
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), PasswordCost)
	return string(b), err
}

var dummyHash = sync.OnceValue(func() []byte {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	b, err := bcrypt.GenerateFromPassword(secret, PasswordCost)
	if err != nil {
		panic(err)
	}
	return b
})

// VerifyPassword, parolayı bcrypt hash'iyle karşılaştırır. hash boşsa (kullanıcı yok)
// aynı maliyette sahte bir karşılaştırma yapılır; böylece var olmayan kullanıcılar
// yanıt süresinden ayırt edilemez. bcrypt 72 bayttan sonrasını yok saydığı için daha
// uzun parolalar her zaman reddedilir.
func VerifyPassword(hash, password string) bool {
	if hash == "" || len(password) > 72 {
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}
