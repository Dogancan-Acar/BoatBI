package store

import (
	"context"
	"crypto/rand"
	"math/big"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/domain"
)

const refAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // karışan 0/O/1/I yok

// NewReference, "DEMO-7K3QX9" biçiminde rastgele referans üretir.
func NewReference() string {
	b := make([]byte, 6)
	max := big.NewInt(int64(len(refAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err) // crypto/rand başarısızlığı kurtarılamaz
		}
		b[i] = refAlphabet[n.Int64()]
	}
	return domain.ReservationRefPx + string(b)
}

const reservationSelect = `
SELECT r.id, r.reference, r.trip_id, t.trip_date, b.id, b.name, r.created_at,
       r.passenger_count, r.unit_price_kurus, r.campaign_id, r.source, r.status, r.attended_count
FROM reservations r
JOIN trips t ON t.id = r.trip_id
JOIN boats b ON b.id = t.boat_id`

func scanReservation(row interface{ Scan(...any) error }) (domain.Reservation, error) {
	var r domain.Reservation
	err := row.Scan(&r.ID, &r.Reference, &r.TripID, &r.TripDate, &r.BoatID, &r.BoatName, &r.CreatedAt,
		&r.PassengerCount, &r.UnitPriceKurus, &r.CampaignID, &r.Source, &r.Status, &r.AttendedCount)
	return r, err
}

func getReservation(ctx context.Context, q DBTX, id uuid.UUID) (domain.Reservation, error) {
	r, err := scanReservation(q.QueryRow(ctx, reservationSelect+" WHERE r.id = $1", id))
	if isNoRows(err) {
		return r, apperr.NotFound("Rezervasyon bulunamadı.")
	}
	return r, err
}

type ReservationFilter struct {
	OperatorID uuid.UUID
	BoatID     *uuid.UUID
	TripID     *uuid.UUID
	From, To   *time.Time
	Status     string
	Limit      int
	Offset     int
}

func (s *Store) ListReservations(ctx context.Context, f ReservationFilter) ([]domain.Reservation, int, error) {
	w := &where{}
	w.add("b.operator_id = ?", f.OperatorID)
	if f.BoatID != nil {
		w.add("b.id = ?", *f.BoatID)
	}
	if f.TripID != nil {
		w.add("r.trip_id = ?", *f.TripID)
	}
	if f.From != nil {
		w.add("t.trip_date >= ?", *f.From)
	}
	if f.To != nil {
		w.add("t.trip_date <= ?", *f.To)
	}
	if f.Status != "" {
		w.add("r.status = ?", f.Status)
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM reservations r
		JOIN trips t ON t.id = r.trip_id JOIN boats b ON b.id = t.boat_id`+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	sql := reservationSelect + w.sql() + " ORDER BY t.trip_date, r.created_at, r.id LIMIT " +
		w.next(f.Limit) + " OFFSET " + w.next(f.Offset)
	rows, err := s.pool.Query(ctx, sql, w.args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []domain.Reservation{}
	for rows.Next() {
		r, err := scanReservation(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

type CreateReservationInput struct {
	TripID         uuid.UUID
	PassengerCount int
	Source         string
	// QuotedUnitPrice public akışta zorunludur; güncel fiyatla eşleşmezse price_changed.
	QuotedUnitPrice *int64
	// OperatorID verilirse tur bu işletmeye ait olmalıdır (admin manuel kayıt).
	OperatorID *uuid.UUID
	Today      time.Time
}

func capacityExceeded(remaining int) *apperr.Error {
	return apperr.New(http.StatusConflict, "capacity_exceeded",
		"Bu tur için yeterli boş yer yok.", map[string]any{"remaining": remaining})
}

func tripUnavailable() *apperr.Error {
	return apperr.New(http.StatusConflict, "trip_unavailable",
		"Bu tur artık rezervasyona açık değil.", nil)
}

// lockedTrip, FOR UPDATE ile kilitlenmiş tur bilgisi.
type lockedTrip struct {
	date       time.Time
	status     string
	capacity   int
	price      int64
	campaignID *uuid.UUID
	boatActive bool
	operatorID uuid.UUID
}

func lockTrip(ctx context.Context, tx pgx.Tx, tripID uuid.UUID) (lockedTrip, error) {
	var lt lockedTrip
	err := tx.QueryRow(ctx, `
		SELECT t.trip_date, t.status, t.capacity_snapshot, t.current_price_kurus, t.campaign_id,
		       b.is_active, b.operator_id
		FROM trips t JOIN boats b ON b.id = t.boat_id
		WHERE t.id = $1
		FOR UPDATE OF t`, tripID).Scan(&lt.date, &lt.status, &lt.capacity, &lt.price, &lt.campaignID,
		&lt.boatActive, &lt.operatorID)
	if isNoRows(err) {
		return lt, apperr.NotFound("Tur bulunamadı.")
	}
	return lt, err
}

func reservedPassengers(ctx context.Context, tx pgx.Tx, tripID uuid.UUID, excludeID *uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(passenger_count), 0)::int FROM reservations
		WHERE trip_id = $1 AND status <> 'cancelled' AND ($2::uuid IS NULL OR id <> $2)`,
		tripID, excludeID).Scan(&n)
	return n, err
}

// CreateReservation, turu transaction içinde FOR UPDATE ile kilitler; böylece aynı son
// koltuğu iki istek alamaz. Fiyat ve kalan kapasiteyi backend belirler.
func (s *Store) CreateReservation(ctx context.Context, in CreateReservationInput) (domain.Reservation, error) {
	var id uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		lt, err := lockTrip(ctx, tx, in.TripID)
		if err != nil {
			return err
		}
		if in.OperatorID != nil && lt.operatorID != *in.OperatorID {
			return apperr.NotFound("Tur bulunamadı.")
		}
		if in.OperatorID == nil && !lt.boatActive {
			return apperr.NotFound("Tur bulunamadı.")
		}
		if lt.status != domain.TripScheduled || lt.date.Before(in.Today) {
			return tripUnavailable()
		}
		if in.QuotedUnitPrice != nil && *in.QuotedUnitPrice != lt.price {
			return apperr.New(http.StatusConflict, "price_changed",
				"Tur fiyatı güncellendi. Lütfen yeni fiyatı onaylayın.",
				map[string]any{"current_unit_price_kurus": lt.price})
		}
		reserved, err := reservedPassengers(ctx, tx, in.TripID, nil)
		if err != nil {
			return err
		}
		remaining := lt.capacity - reserved
		if remaining < 0 {
			remaining = 0
		}
		if in.PassengerCount > remaining {
			return capacityExceeded(remaining)
		}
		for attempt := 0; attempt < 8; attempt++ {
			err = tx.QueryRow(ctx, `
				INSERT INTO reservations (trip_id, reference, passenger_count, unit_price_kurus, campaign_id, source, status)
				VALUES ($1, $2, $3, $4, $5, $6, 'confirmed')
				ON CONFLICT (reference) DO NOTHING
				RETURNING id`, in.TripID, NewReference(), in.PassengerCount, lt.price, lt.campaignID, in.Source).Scan(&id)
			if !isNoRows(err) {
				return err
			}
		}
		return apperr.Internal()
	})
	if err != nil {
		return domain.Reservation{}, err
	}
	return getReservation(ctx, s.pool, id)
}

type ReservationPatch struct {
	Status        *string
	AttendedCount *int
	Today         time.Time
}

// UpdateReservation, iptal/katılım günceller. İptalden geri alma kapasite kontrolü yapar.
func (s *Store) UpdateReservation(ctx context.Context, operatorID, id uuid.UUID, p ReservationPatch) (domain.Reservation, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var tripID uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT r.trip_id FROM reservations r
			JOIN trips t ON t.id = r.trip_id JOIN boats b ON b.id = t.boat_id
			WHERE r.id = $1 AND b.operator_id = $2`, id, operatorID).Scan(&tripID)
		if isNoRows(err) {
			return apperr.NotFound("Rezervasyon bulunamadı.")
		}
		if err != nil {
			return err
		}
		// Kilit sırası: önce tur, sonra rezervasyon (rezervasyon oluşturma ile aynı sıra).
		lt, err := lockTrip(ctx, tx, tripID)
		if err != nil {
			return err
		}
		cur, err := scanReservation(tx.QueryRow(ctx, reservationSelect+" WHERE r.id = $1 FOR UPDATE OF r", id))
		if err != nil {
			return err
		}

		newStatus := cur.Status
		newAttended := cur.AttendedCount
		if p.AttendedCount != nil {
			if lt.date.After(p.Today) {
				return apperr.ValidationField("attended_count", "Katılım tur tarihinden önce girilemez.")
			}
			if *p.AttendedCount < 0 || *p.AttendedCount > cur.PassengerCount {
				return apperr.ValidationField("attended_count", "Katılım 0 ile kişi sayısı arasında olmalı.")
			}
			v := *p.AttendedCount
			newAttended = &v
			if p.Status == nil {
				if v > 0 {
					newStatus = domain.ResCompleted
				} else {
					newStatus = domain.ResNoShow
				}
			}
		}
		if p.Status != nil {
			newStatus = *p.Status
			switch newStatus {
			case domain.ResCompleted:
				if lt.date.After(p.Today) {
					return apperr.ValidationField("status", "Gelecek tarihli rezervasyon tamamlandı olarak işaretlenemez.")
				}
				if newAttended == nil {
					v := cur.PassengerCount
					newAttended = &v
				}
			case domain.ResNoShow:
				if lt.date.After(p.Today) {
					return apperr.ValidationField("status", "Gelecek tarihli rezervasyon gelmedi olarak işaretlenemez.")
				}
				if p.AttendedCount != nil && *p.AttendedCount != 0 {
					return apperr.ValidationField("attended_count", "Gelmedi durumunda katılım 0 olmalı.")
				}
				zero := 0
				newAttended = &zero
			case domain.ResConfirmed:
				if p.AttendedCount == nil {
					newAttended = nil
				}
			}
		}

		// İptalden aktife dönüş kapasite gerektirir.
		if cur.Status == domain.ResCancelled && newStatus != domain.ResCancelled {
			if lt.status == domain.TripCancelled {
				return tripUnavailable()
			}
			reserved, err := reservedPassengers(ctx, tx, tripID, &id)
			if err != nil {
				return err
			}
			if remaining := lt.capacity - reserved; cur.PassengerCount > remaining {
				if remaining < 0 {
					remaining = 0
				}
				return capacityExceeded(remaining)
			}
		}

		_, err = tx.Exec(ctx, `UPDATE reservations SET status = $2, attended_count = $3, updated_at = now() WHERE id = $1`,
			id, newStatus, newAttended)
		return err
	})
	if err != nil {
		return domain.Reservation{}, err
	}
	return getReservation(ctx, s.pool, id)
}
