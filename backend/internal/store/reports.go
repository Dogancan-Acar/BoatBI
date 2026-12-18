package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AIReport, ai_reports tablosundaki kayıt.
type AIReport struct {
	ID             uuid.UUID
	BoatID         uuid.UUID
	RangeStart     time.Time
	RangeEnd       time.Time
	ForecastDate   *time.Time
	SummaryHash    string
	ModelName      *string
	InputSummary   json.RawMessage
	OutputJSON     json.RawMessage
	Source         string
	FallbackReason *string
	CreatedAt      time.Time
}

const reportColumns = `a.id, a.boat_id, a.requested_range_start, a.requested_range_end, a.forecast_date,
	a.summary_hash, a.model_name, a.input_summary, a.output_json, a.source, a.fallback_reason, a.created_at`

func scanReport(row interface{ Scan(...any) error }) (AIReport, error) {
	var r AIReport
	err := row.Scan(&r.ID, &r.BoatID, &r.RangeStart, &r.RangeEnd, &r.ForecastDate, &r.SummaryHash,
		&r.ModelName, &r.InputSummary, &r.OutputJSON, &r.Source, &r.FallbackReason, &r.CreatedAt)
	return r, err
}

func (s *Store) InsertAIReport(ctx context.Context, r AIReport) (AIReport, error) {
	return scanReport(s.pool.QueryRow(ctx, `
		INSERT INTO ai_reports AS a (boat_id, requested_range_start, requested_range_end, forecast_date,
			summary_hash, model_name, input_summary, output_json, source, fallback_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING `+reportColumns,
		r.BoatID, r.RangeStart, r.RangeEnd, r.ForecastDate, r.SummaryHash, r.ModelName,
		r.InputSummary, r.OutputJSON, r.Source, r.FallbackReason))
}

// CachedAIReport, aynı özet hash'i ve kaynak/model için en son raporu döndürür.
func (s *Store) CachedAIReport(ctx context.Context, boatID uuid.UUID, hash, source string, model *string) (*AIReport, error) {
	r, err := scanReport(s.pool.QueryRow(ctx, `SELECT `+reportColumns+` FROM ai_reports a
		WHERE a.boat_id = $1 AND a.summary_hash = $2 AND a.source = $3
		  AND a.model_name IS NOT DISTINCT FROM $4
		ORDER BY a.created_at DESC LIMIT 1`, boatID, hash, source, model))
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LatestAIReport, işletmenin (isteğe bağlı tekne) en son raporu; yoksa nil.
func (s *Store) LatestAIReport(ctx context.Context, operatorID uuid.UUID, boatID *uuid.UUID) (*AIReport, error) {
	w := &where{}
	w.add("b.operator_id = ?", operatorID)
	if boatID != nil {
		w.add("a.boat_id = ?", *boatID)
	}
	r, err := scanReport(s.pool.QueryRow(ctx, `SELECT `+reportColumns+` FROM ai_reports a
		JOIN boats b ON b.id = a.boat_id`+w.sql()+` ORDER BY a.created_at DESC LIMIT 1`, w.args...))
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}
