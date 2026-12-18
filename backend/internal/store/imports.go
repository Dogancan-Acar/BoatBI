package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/importer"
)

// CountExistingTripDates, önizleme için teknede zaten turu olan günleri sayar.
// Çağıran teknenin işletmeye ait olduğunu önceden doğrulamalıdır.
func (s *Store) CountExistingTripDates(ctx context.Context, boatID uuid.UUID, trips []importer.Row) (int, error) {
	existing, err := existingTripDates(ctx, s.pool, boatID, trips)
	return len(existing), err
}

func existingTripDates(ctx context.Context, db DBTX, boatID uuid.UUID, trips []importer.Row) (map[string]bool, error) {
	days := make([]time.Time, len(trips))
	for i, trip := range trips {
		days[i] = trip.Date
	}
	rows, err := db.Query(ctx, `SELECT trip_date FROM trips WHERE boat_id = $1 AND trip_date = ANY($2::date[])`, boatID, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out[dates.Format(d)] = true
	}
	return out, rows.Err()
}

// ImportHistory, geçmiş turları tek transaction içinde ekler; mevcut tarihler atlanır.
func (s *Store) ImportHistory(ctx context.Context, operatorID, boatID uuid.UUID, rows []importer.Row) (importer.Result, error) {
	var res importer.Result
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Aynı tekneye eşzamanlı yüklemeleri sıraya al; atlanan satırlar kampanya oluşturmasın.
		var locked uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM boats WHERE id = $1 AND operator_id = $2 FOR NO KEY UPDATE`, boatID, operatorID).Scan(&locked)
		if isNoRows(err) {
			return apperr.NotFound("Tekne bulunamadı.")
		}
		if err != nil {
			return err
		}
		existing, err := existingTripDates(ctx, tx, boatID, rows)
		if err != nil {
			return err
		}
		pending := make([]importer.Row, 0, len(rows)-len(existing))
		for _, row := range rows {
			if !existing[dates.Format(row.Date)] {
				pending = append(pending, row)
			}
		}
		res, err = importer.Load(ctx, tx, boatID, pending)
		res.Skipped += len(existing)
		return err
	})
	return res, err
}
