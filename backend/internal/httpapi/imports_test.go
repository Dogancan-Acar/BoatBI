package httpapi

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"tekneturu/backend/internal/importer"
)

// Şablon, içe aktarıcının kabul ettiği biçimde olmalı (noktalı virgül, ondalık virgül, BOM).
func TestImportTemplateParses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	if err := (&server{}).importTemplate(c); err != nil {
		t.Fatal(err)
	}
	rows, err := importer.Parse(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1].PriceKurus != 105050 || rows[0].Costs == nil || rows[1].Campaign == "" {
		t.Fatalf("şablon satırları beklenmedik: %+v", rows)
	}
	s := importSummary(rows)
	if s["date_from"] != "2025-06-14" || s["date_to"] != "2025-06-17" || s["has_costs"] != true {
		t.Fatalf("özet yanlış: %v", s)
	}
}

func TestImportBodyLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit(c))
		c.Next()
	})
	router.POST(importRoute, wrap(func(c *gin.Context) error {
		data, err := readImportFile(c)
		if err != nil {
			return err
		}
		if len(data) != maxImportBytes {
			t.Errorf("dosya boyutu %d, %d bekleniyordu", len(data), maxImportBytes)
		}
		return nil
	}))
	router.POST("/api/v1/admin/boats", func(c *gin.Context) {
		if _, err := io.Copy(io.Discard, c.Request.Body); err != nil {
			c.Status(http.StatusRequestEntityTooLarge)
		}
	})

	for _, tt := range []struct {
		name, path string
		size, want int
	}{
		{"dosya sınırda", "/api/v1/admin/boats/test/import", maxImportBytes, http.StatusOK},
		{"dosya sınırı aşıldı", "/api/v1/admin/boats/test/import", maxImportBytes + 1, http.StatusUnprocessableEntity},
		{"form sınırı aşıldı", "/api/v1/admin/boats/test/import", maxImportBytes + defaultBodyMax, http.StatusUnprocessableEntity},
		{"başka rota", "/api/v1/admin/boats", defaultBodyMax, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			file, err := form.CreateFormFile("file", "test.CSV")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(file, strings.Repeat("a", tt.size)); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, tt.path, &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Fatalf("HTTP durumu %d, %d bekleniyordu: %s", w.Code, tt.want, w.Body.String())
			}
		})
	}
}
