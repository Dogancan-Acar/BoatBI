package httpapi

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/importer"
)

const (
	importRoute    = "/api/v1/admin/boats/:id/import"
	maxImportBytes = 2 << 20 // 2 MB dosya
	maxImportRows  = 5000
	defaultBodyMax = 64 << 10
)

// bodyLimit, istek gövdesi sınırıdır; yalnız CSV yükleme rotası 2 MB dosya + form payı alır.
func bodyLimit(c *gin.Context) int64 {
	if c.Request.Method == http.MethodPost && c.FullPath() == importRoute {
		return maxImportBytes + defaultBodyMax
	}
	return defaultBodyMax
}

func importFileErr(message string) error {
	return apperr.New(http.StatusUnprocessableEntity, "validation_error", message,
		map[string]any{"fields": map[string]string{"file": message}})
}

// readImportFile, multipart "file" alanındaki CSV'yi okur ve UTF-8'e çevirir.
func readImportFile(c *gin.Context) ([]byte, error) {
	tooLarge := importFileErr("Dosya en fazla 2 MB olabilir.")
	fh, err := c.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr), strings.Contains(err.Error(), "request body too large"):
			return nil, tooLarge
		case errors.Is(err, http.ErrMissingFile):
			return nil, importFileErr("Yüklenecek CSV dosyasını seçin.")
		default:
			return nil, apperr.BadRequest("Dosya yüklenemedi; form multipart/form-data olmalı.")
		}
	}
	if fh.Size > maxImportBytes {
		return nil, tooLarge
	}
	if !strings.EqualFold(filepath.Ext(fh.Filename), ".csv") {
		return nil, importFileErr("Yalnız .csv dosyası yüklenebilir. Excel'de \"CSV UTF-8\" veya \"CSV (noktalı virgülle ayrılmış)\" olarak kaydedin.")
	}
	f, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImportBytes {
		return nil, tooLarge
	}
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.IndexByte(data, 0) >= 0 {
		return nil, importFileErr("Dosya CSV değil (Excel çalışma kitabı olabilir). Excel'de \"CSV UTF-8\" olarak kaydedip tekrar deneyin.")
	}
	return importer.ToUTF8(data), nil
}

func (s *server) importTrips(c *gin.Context) error {
	ctx := c.Request.Context()
	boatID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return apperr.NotFound("Tekne bulunamadı.")
	}
	var dryRun bool
	switch strings.ToLower(strings.TrimSpace(c.Query("dry_run"))) {
	case "", "false", "0":
	case "true", "1":
		dryRun = true
	default:
		return apperr.ValidationField("dry_run", "true veya false olmalı.")
	}
	if _, err := s.db.BoatForOperator(ctx, operator(c), boatID); err != nil {
		return err
	}
	data, err := readImportFile(c)
	if err != nil {
		return err
	}
	rows, err := importer.ParseWith(bytes.NewReader(data), importer.Options{Before: s.clock.Today()})
	if err != nil {
		return importFileErr(err.Error())
	}
	if len(rows) > maxImportRows {
		return importFileErr("Tek seferde en fazla 5000 satır yüklenebilir; dosyayı bölün.")
	}

	summary := importSummary(rows)
	summary["dry_run"] = dryRun
	if dryRun {
		days := make([]time.Time, len(rows))
		for i, r := range rows {
			days[i] = r.Date
		}
		existing, err := s.db.ExistingTripDates(ctx, boatID, days)
		if err != nil {
			return err
		}
		summary["inserted"] = len(rows) - len(existing)
		summary["skipped_existing"] = len(existing)
	} else {
		res, err := s.db.ImportHistory(ctx, boatID, rows)
		if err != nil {
			return err
		}
		summary["inserted"] = res.Inserted
		summary["skipped_existing"] = res.Skipped
	}
	writeData(c, http.StatusOK, summary)
	return nil
}

func importSummary(rows []importer.Row) gin.H {
	from, to := rows[0].Date, rows[0].Date
	synthetic := false
	campaigns := []string{}
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Date.Before(from) {
			from = r.Date
		}
		if r.Date.After(to) {
			to = r.Date
		}
		synthetic = synthetic || r.Synthetic
		if r.Campaign != "" && !seen[r.Campaign] {
			seen[r.Campaign] = true
			campaigns = append(campaigns, r.Campaign)
		}
	}
	return gin.H{
		"rows": len(rows), "date_from": dates.Format(from), "date_to": dates.Format(to),
		"synthetic": synthetic, "campaigns": campaigns, "has_costs": rows[0].Costs != nil,
	}
}

// importTemplate, Türkçe Excel'in doğrudan açabileceği noktalı virgüllü, UTF-8 BOM'lu şablondur.
func (s *server) importTemplate(c *gin.Context) error {
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	w.UseCRLF = true
	records := [][]string{
		append(append([]string{}, importer.RequiredColumns...), importer.OptionalColumns...),
		{"2025-06-14", "24", "22", "1200", "Yok", "0", "Güneşli", "Hayır", "4200", "1800", "3500", "500", "Gerçek"},
		{"2025-06-17", "24", "16", "1050,50", "Hafta içi indirimi", "10", "Parçalı bulutlu", "Hayır", "4000", "1600", "3500", "0", "Gerçek"},
	}
	if err := w.WriteAll(records); err != nil {
		return err
	}
	c.Header("Content-Disposition", `attachment; filename="bootiq_sablon.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
	return nil
}
