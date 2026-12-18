package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/importer"
)

// ExistingTripDates, verilen günlerden teknede zaten turu olanları (YYYY-MM-DD) döndürür.
// Çağıran teknenin işletmeye ait olduğunu önceden doğrulamalıdır.
func (s *Store) ExistingTripDates(ctx context.Context, boatID uuid.UUID, days []time.Time) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT trip_date FROM trips WHERE boat_id = $1 AND trip_date = ANY($2::date[])`, boatID, days)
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
// Çağıran teknenin işletmeye ait olduğunu önceden doğrulamalıdır.
func (s *Store) ImportHistory(ctx context.Context, boatID uuid.UUID, rows []importer.Row) (importer.Result, error) {
	var res importer.Result
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = importer.Load(ctx, tx, boatID, rows)
		return err
	})
	return res, err
}
