package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/domain"
)

// tripSelect, tur satırını ve iptal edilmemiş rezervasyon toplamlarını tek sorguda getirir.
const tripSelect = `
SELECT t.id, t.boat_id, b.name, t.trip_date, t.status, t.capacity_snapshot, t.current_price_kurus,
       c.id, c.name, c.kind, c.discount_percent,
       t.weather_category, t.temperature_c, t.wind_kmh, t.holiday, t.data_origin,
       tc.fuel_kurus, tc.food_kurus, tc.staff_kurus, tc.other_kurus,
       COALESCE(r.reserved, 0), COALESCE(r.booked, 0), COALESCE(r.active_count, 0),
       COALESCE(r.attended_known, 0), COALESCE(r.attended_sum, 0), COALESCE(r.attended_revenue, 0),
       t.created_at
FROM trips t
JOIN boats b ON b.id = t.boat_id
LEFT JOIN campaigns c ON c.id = t.campaign_id
LEFT JOIN trip_costs tc ON tc.trip_id = t.id
LEFT JOIN LATERAL (
    SELECT SUM(rr.passenger_count)::int                                   AS reserved,
           SUM(rr.passenger_count::bigint * rr.unit_price_kurus)::bigint   AS booked,
           COUNT(*)::int                                                  AS active_count,
           COUNT(rr.attended_count)::int                                  AS attended_known,
           COALESCE(SUM(rr.attended_count), 0)::int                       AS attended_sum,
           COALESCE(SUM(rr.attended_count::bigint * rr.unit_price_kurus), 0)::bigint AS attended_revenue
    FROM reservations rr
    WHERE rr.trip_id = t.id AND rr.status <> 'cancelled'
) r ON true`

func scanTrip(row interface{ Scan(...any) error }) (domain.Trip, error) {
	var t domain.Trip
	var fuel, food, staff, other *int64
	err := row.Scan(&t.ID, &t.BoatID, &t.BoatName, &t.TripDate, &t.Status, &t.Capacity, &t.UnitPriceKurus,
		&t.CampaignID, &t.CampaignName, &t.CampaignKind, &t.CampaignPercent,
		&t.WeatherCategory, &t.TemperatureC, &t.WindKmh, &t.Holiday, &t.DataOrigin,
		&fuel, &food, &staff, &other,
		&t.ReservedPassengers, &t.BookedAmountKurus, &t.ActiveReservations,
		&t.AttendanceKnownCount, &t.AttendedSum, &t.AttendedRevenueKurus,
		&t.CreatedAt)
	if err != nil {
		return t, err
	}
	if fuel != nil {
		t.Costs = &domain.Costs{FuelKurus: *fuel, FoodKurus: *food, StaffKurus: *staff, OtherKurus: *other}
	}
	return t, nil
}

type TripFilter struct {
	OperatorID       *uuid.UUID
	BoatID           *uuid.UUID
	BoatSlug         string
	ActiveBoatOnly   bool
	TripID           *uuid.UUID
	From, To         *time.Time
	Status           string
	ExcludeCancelled bool
}

func (s *Store) ListTrips(ctx context.Context, f TripFilter) ([]domain.Trip, error) {
	return listTrips(ctx, s.pool, f)
}

func listTrips(ctx context.Context, q DBTX, f TripFilter) ([]domain.Trip, error) {
	w := &where{}
	if f.OperatorID != nil {
		w.add("b.operator_id = ?", *f.OperatorID)
	}
	if f.BoatID != nil {
		w.add("t.boat_id = ?", *f.BoatID)
	}
	if f.BoatSlug != "" {
		w.add("b.slug = ?", f.BoatSlug)
	}
	if f.ActiveBoatOnly {
		w.raw("b.is_active")
	}
	if f.TripID != nil {
		w.add("t.id = ?", *f.TripID)
	}
	if f.From != nil {
		w.add("t.trip_date >= ?", *f.From)
	}
	if f.To != nil {
		w.add("t.trip_date <= ?", *f.To)
	}
	if f.Status != "" {
		w.add("t.status = ?", f.Status)
	}
	if f.ExcludeCancelled {
		w.raw("t.status <> 'cancelled'")
	}
	rows, err := q.Query(ctx, tripSelect+w.sql()+" ORDER BY t.trip_date, b.name, t.id", w.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Trip{}
	for rows.Next() {
		t, err := scanTrip(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func getTrip(ctx context.Context, q DBTX, operatorID, tripID uuid.UUID) (domain.Trip, error) {
	trips, err := listTrips(ctx, q, TripFilter{OperatorID: &operatorID, TripID: &tripID})
	if err != nil {
		return domain.Trip{}, err
	}
	if len(trips) == 0 {
		return domain.Trip{}, apperr.NotFound("Tur bulunamadı.")
	}
	return trips[0], nil
}

func (s *Store) TripForOperator(ctx context.Context, operatorID, tripID uuid.UUID) (domain.Trip, error) {
	return getTrip(ctx, s.pool, operatorID, tripID)
}

// NextTrip, bugün ve sonrasındaki ilk planlı turu döndürür (yoksa nil).
func (s *Store) NextTrip(ctx context.Context, operatorID uuid.UUID, boatID *uuid.UUID, today time.Time) (*domain.Trip, error) {
	w := &where{}
	w.add("b.operator_id = ?", operatorID)
	if boatID != nil {
		w.add("t.boat_id = ?", *boatID)
	}
	w.add("t.trip_date >= ?", today)
	w.raw("t.status = 'scheduled'")
	rows, err := s.pool.Query(ctx, tripSelect+w.sql()+" ORDER BY t.trip_date, b.name, t.id LIMIT 1", w.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	t, err := scanTrip(rows)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// LatestPrice, teknenin verilen gün tipindeki en son tur fiyatını döndürür (tahmin için).
func (s *Store) LatestPrice(ctx context.Context, boatID uuid.UUID, dayType string, before time.Time) (int64, bool, error) {
	var price int64
	err := s.pool.QueryRow(ctx, `
		SELECT current_price_kurus FROM trips
		WHERE boat_id = $1 AND status <> 'cancelled' AND trip_date <= $2
		  AND (CASE WHEN EXTRACT(ISODOW FROM trip_date) >= 6 THEN 'weekend' ELSE 'weekday' END) = $3
		ORDER BY trip_date DESC LIMIT 1`, boatID, before, dayType).Scan(&price)
	if isNoRows(err) {
		return 0, false, nil
	}
	return price, err == nil, err
}

type CreateTripInput struct {
	BoatID         uuid.UUID
	TripDate       time.Time
	UnitPriceKurus int64
	CampaignID     *uuid.UUID
	Capacity       *int
	Holiday        bool
}

func (s *Store) CreateTrip(ctx context.Context, operatorID uuid.UUID, in CreateTripInput) (domain.Trip, error) {
	boat, err := s.BoatForOperator(ctx, operatorID, in.BoatID)
	if err != nil {
		return domain.Trip{}, err
	}
	if in.CampaignID != nil {
		if err := s.checkCampaignForBoat(ctx, operatorID, *in.CampaignID, boat.ID); err != nil {
			return domain.Trip{}, err
		}
	}
	capacity := boat.Capacity
	if in.Capacity != nil {
		capacity = *in.Capacity
	}
	var id uuid.UUID
	err = s.pool.QueryRow(ctx, `
		INSERT INTO trips (boat_id, trip_date, capacity_snapshot, current_price_kurus, campaign_id, holiday, data_origin)
		VALUES ($1, $2, $3, $4, $5, $6, 'app')
		ON CONFLICT (boat_id, trip_date) DO NOTHING
		RETURNING id`, boat.ID, in.TripDate, capacity, in.UnitPriceKurus, in.CampaignID, in.Holiday).Scan(&id)
	if isNoRows(err) {
		return domain.Trip{}, apperr.Conflict("Bu tekne için bu tarihte zaten bir tur var.")
	}
	if err != nil {
		return domain.Trip{}, err
	}
	return s.TripForOperator(ctx, operatorID, id)
}

func (s *Store) checkCampaignForBoat(ctx context.Context, operatorID, campaignID, boatID uuid.UUID) error {
	c, err := s.CampaignForOperator(ctx, operatorID, campaignID)
	if err != nil {
		if _, ok := apperr.As(err); ok {
			return apperr.ValidationField("campaign_id", "Kampanya bulunamadı.")
		}
		return err
	}
	if c.BoatID != boatID {
		return apperr.ValidationField("campaign_id", "Kampanya bu tekneye ait değil.")
	}
	return nil
}

type TripPatch struct {
	UnitPriceKurus *int64
	CampaignSet    bool
	CampaignID     *uuid.UUID
	Status         *string
	Costs          *domain.Costs
	Today          time.Time
}

// UpdateTrip, turu kilitleyerek günceller. Fiyat değişikliği mevcut rezervasyonları etkilemez.
func (s *Store) UpdateTrip(ctx context.Context, operatorID, tripID uuid.UUID, p TripPatch) (domain.Trip, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var boatID uuid.UUID
		var tripDate time.Time
		err := tx.QueryRow(ctx, `
			SELECT t.boat_id, t.trip_date FROM trips t JOIN boats b ON b.id = t.boat_id
			WHERE t.id = $1 AND b.operator_id = $2 FOR UPDATE OF t`, tripID, operatorID).Scan(&boatID, &tripDate)
		if isNoRows(err) {
			return apperr.NotFound("Tur bulunamadı.")
		}
		if err != nil {
			return err
		}
		if p.CampaignSet && p.CampaignID != nil {
			if err := s.checkCampaignForBoat(ctx, operatorID, *p.CampaignID, boatID); err != nil {
				return err
			}
		}
		if p.Status != nil && *p.Status == domain.TripCompleted && tripDate.After(p.Today) {
			return apperr.ValidationField("status", "Gelecek tarihli tur tamamlandı olarak işaretlenemez.")
		}
		if p.UnitPriceKurus != nil {
			if _, err := tx.Exec(ctx, `UPDATE trips SET current_price_kurus = $2, updated_at = now() WHERE id = $1`,
				tripID, *p.UnitPriceKurus); err != nil {
				return err
			}
		}
		if p.CampaignSet {
			if _, err := tx.Exec(ctx, `UPDATE trips SET campaign_id = $2, updated_at = now() WHERE id = $1`,
				tripID, p.CampaignID); err != nil {
				return err
			}
		}
		if p.Status != nil {
			if _, err := tx.Exec(ctx, `UPDATE trips SET status = $2, updated_at = now() WHERE id = $1`,
				tripID, *p.Status); err != nil {
				return err
			}
		}
		if p.Costs != nil {
			c := p.Costs
			if _, err := tx.Exec(ctx, `
				INSERT INTO trip_costs (trip_id, fuel_kurus, food_kurus, staff_kurus, other_kurus)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (trip_id) DO UPDATE SET fuel_kurus = EXCLUDED.fuel_kurus, food_kurus = EXCLUDED.food_kurus,
					staff_kurus = EXCLUDED.staff_kurus, other_kurus = EXCLUDED.other_kurus, updated_at = now()`,
				tripID, c.FuelKurus, c.FoodKurus, c.StaffKurus, c.OtherKurus); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return domain.Trip{}, err
	}
	return s.TripForOperator(ctx, operatorID, tripID)
}
