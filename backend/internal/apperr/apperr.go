// Package apperr, API'ye kadar taşınan tipli uygulama hatalarını tanımlar.
package apperr

import (
	"errors"
	"net/http"
)

// Error, HTTP durum kodu ve sözleşmedeki hata kodunu taşır.
type Error struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// As, err zincirinde *Error arar.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

func New(status int, code, message string, details map[string]any) *Error {
	return &Error{Status: status, Code: code, Message: message, Details: details}
}

func BadRequest(message string) *Error {
	return New(http.StatusBadRequest, "bad_request", message, nil)
}

func Unauthorized() *Error {
	return New(http.StatusUnauthorized, "unauthorized", "Oturum açmanız gerekiyor.", nil)
}

func NotFound(message string) *Error {
	if message == "" {
		message = "Kayıt bulunamadı."
	}
	return New(http.StatusNotFound, "not_found", message, nil)
}

func Conflict(message string) *Error {
	return New(http.StatusConflict, "conflict", message, nil)
}

func RateLimited() *Error {
	return New(http.StatusTooManyRequests, "rate_limited", "Çok fazla istek gönderildi. Lütfen biraz sonra tekrar deneyin.", nil)
}

func Internal() *Error {
	return New(http.StatusInternalServerError, "internal", "Beklenmeyen bir sunucu hatası oluştu.", nil)
}

// Fields, alan bazlı doğrulama hatalarını biriktirir.
type Fields map[string]string

func (f Fields) Add(field, message string) {
	if _, exists := f[field]; !exists {
		f[field] = message
	}
}

// Err, alan hatası varsa 422 döndürür, yoksa nil.
func (f Fields) Err() error {
	if len(f) == 0 {
		return nil
	}
	return Validation(f)
}

func Validation(fields Fields) *Error {
	return New(http.StatusUnprocessableEntity, "validation_error", "Gönderilen bilgilerde hata var.",
		map[string]any{"fields": map[string]string(fields)})
}

func ValidationField(field, message string) *Error {
	return Validation(Fields{field: message})
}
