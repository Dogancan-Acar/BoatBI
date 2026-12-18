package httpapi

import (
	"net/http/httptest"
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
