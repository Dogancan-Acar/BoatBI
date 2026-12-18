package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/dates"
)

type errorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

type meta struct {
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

func writeData(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"data": data})
}

func writeList(c *gin.Context, data any, m meta) {
	c.JSON(http.StatusOK, gin.H{"data": data, "meta": m})
}

func writeAppErr(c *gin.Context, e *apperr.Error) {
	c.AbortWithStatusJSON(e.Status, gin.H{"error": errorBody{Code: e.Code, Message: e.Message, Details: e.Details}})
}

// writeErr, tipli hataları sözleşmeye göre yazar; diğerlerini detay sızdırmadan 500 olarak döndürür.
func writeErr(c *gin.Context, err error) {
	if e, ok := apperr.As(err); ok {
		writeAppErr(c, e)
		return
	}
	if errors.Is(err, context.Canceled) {
		c.Abort()
		return
	}
	slog.Error("istek işlenemedi", "method", c.Request.Method, "path", c.FullPath(), "error", err.Error())
	writeAppErr(c, apperr.Internal())
}

type handlerFunc func(c *gin.Context) error

func wrap(f handlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := f(c); err != nil {
			writeErr(c, err)
		}
	}
}

// bindJSON, gövdeyi çözer: sözdizimi hatası → 400, tip uyuşmazlığı → 422.
func bindJSON(c *gin.Context, dst any) error {
	if c.Request.Body == nil {
		return apperr.BadRequest("İstek gövdesi boş.")
	}
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var typeErr *json.UnmarshalTypeError
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &typeErr):
			field := typeErr.Field
			if field == "" {
				return apperr.BadRequest("JSON gövdesi beklenen biçimde değil.")
			}
			return apperr.ValidationField(field, "Alan türü geçersiz.")
		case errors.As(err, &maxErr):
			return apperr.BadRequest("İstek gövdesi çok büyük.")
		case errors.Is(err, io.EOF):
			return apperr.BadRequest("İstek gövdesi boş.")
		default:
			return apperr.BadRequest("JSON okunamadı.")
		}
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return apperr.BadRequest("Tek bir JSON nesnesi gönderin.")
	}
	return nil
}

// --- Sorgu parametreleri ---

func queryUUID(c *gin.Context, name string) (*uuid.UUID, error) {
	v := strings.TrimSpace(c.Query(name))
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, apperr.ValidationField(name, "Geçerli bir kimlik (UUID) olmalı.")
	}
	return &id, nil
}

func queryDate(c *gin.Context, name string) (*time.Time, error) {
	v := strings.TrimSpace(c.Query(name))
	if v == "" {
		return nil, nil
	}
	d, err := dates.Parse(v)
	if err != nil {
		return nil, apperr.ValidationField(name, "Tarih YYYY-AA-GG biçiminde olmalı.")
	}
	return &d, nil
}

// dateRange, from/to sorgusunu okur; eksikleri varsayılanlarla doldurur.
func dateRange(c *gin.Context, defFrom, defTo time.Time) (time.Time, time.Time, error) {
	from, err := queryDate(c, "from")
	if err != nil {
		return defFrom, defTo, err
	}
	to, err := queryDate(c, "to")
	if err != nil {
		return defFrom, defTo, err
	}
	f, t := defFrom, defTo
	if from != nil {
		f = *from
	}
	if to != nil {
		t = *to
	}
	if t.Before(f) {
		return f, t, apperr.ValidationField("to", "Bitiş tarihi başlangıçtan önce olamaz.")
	}
	if t.Sub(f) > 5*366*24*time.Hour {
		return f, t, apperr.ValidationField("from", "Tarih aralığı en fazla 5 yıl olabilir.")
	}
	return f, t, nil
}

func parseUUIDField(fields apperr.Fields, name, v string, required bool) *uuid.UUID {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			fields.Add(name, "Zorunlu alan.")
		}
		return nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		fields.Add(name, "Geçerli bir kimlik (UUID) olmalı.")
		return nil
	}
	return &id
}

func parseDateField(fields apperr.Fields, name, v string, required bool) *time.Time {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			fields.Add(name, "Zorunlu alan.")
		}
		return nil
	}
	d, err := dates.Parse(v)
	if err != nil {
		fields.Add(name, "Tarih YYYY-AA-GG biçiminde olmalı.")
		return nil
	}
	return &d
}
