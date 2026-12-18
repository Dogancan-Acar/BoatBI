// Package seed loads synthetic seasons and bookable demo trips atomically.
package seed

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/holidays"
	"tekneturu/backend/internal/store"
)

type vessel struct {
	name, slug          string
	capacity, basePrice int
}

var fleet = []vessel{
	{"Prenses Miraç", "prenses-mirac", 50, 150000},
	{"Mavi Yolcu", "mavi-yolcu", 30, 135000},
}

func seedID(key string) uuid.UUID {
	return uuid.NewSHA1(store.DefaultOperatorID, []byte("synthetic/"+key))
}

// Run only adds missing trips. Existing bookings, edits and cancellations remain intact.
func Run(ctx context.Context, pool *pgxpool.Pool, today time.Time) error {
	today = dates.Date(today.Year(), today.Month(), today.Day())
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(727274002)"); err != nil {
			return err
		}
		for _, v := range fleet {
			if err := loadBoat(ctx, tx, v, today); err != nil {
				return fmt.Errorf("%s: %w", v.name, err)
			}
		}
		return nil
	})
}

func loadBoat(ctx context.Context, tx pgx.Tx, v vessel, today time.Time) error {
	boatID := seedID(v.slug)
	// Reject a slug already owned by a user-created boat instead of seeding their records.
	_, err := tx.Exec(ctx, `INSERT INTO boats(id,operator_id,name,slug,capacity,created_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(id) DO NOTHING`,
		boatID, store.DefaultOperatorID, v.name, v.slug, v.capacity, dates.Date(today.Year()-3, 1, 1))
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT capacity FROM boats WHERE id=$1 AND operator_id=$2 AND slug=$3`,
		boatID, store.DefaultOperatorID, v.slug).Scan(&v.capacity)
	if err != nil {
		return err
	}

	lastSeason := today.Year()
	if today.Month() <= time.September {
		lastSeason--
	}
	end := dates.AddDays(today, 13)
	for y := lastSeason - 1; y <= end.Year(); y++ {
		jan := dates.Date(y, 1, 1)
		campaign := seedID(fmt.Sprintf("%s/weekday/%d", v.slug, y))
		_, err = tx.Exec(ctx, `INSERT INTO campaigns(id,boat_id,name,kind,discount_percent,start_date,end_date,created_at)
  VALUES($1,$2,$3,'weekday_discount',15,$4,$5,$6) ON CONFLICT(id) DO NOTHING`,
			campaign, boatID, fmt.Sprintf("Hafta içi indirimi %d", y), jan, dates.Date(y, 12, 31), jan)
		if err != nil {
			return err
		}
		for d := jan; d.Year() == y && !d.After(end); d = dates.AddDays(d, 1) {
			if d.Before(today) && (d.Month() < time.May || d.Month() > time.September) {
				continue
			}
			if err := loadTrip(ctx, tx, v, boatID, campaign, d, today); err != nil {
				return fmt.Errorf("%s: %w", dates.Format(d), err)
			}
		}
	}
	return nil
}

func loadTrip(ctx context.Context, tx pgx.Tx, v vessel, boatID, campaignID uuid.UUID, d, today time.Time) error {
	key := v.slug + "/" + dates.Format(d)
	id := seedID(key)
	r := rand.New(rand.NewPCG(binary.BigEndian.Uint64(id[:8]), binary.BigEndian.Uint64(id[8:])))
	holiday := holidays.IsHoliday(d)
	weekend := dates.DayType(d) == dates.Weekend
	highSeason := d.Month() == time.July || d.Month() == time.August
	weather := []string{"sunny", "sunny", "sunny", "sunny", "partly_cloudy", "partly_cloudy", "cloudy", "windy", "rainy"}[r.IntN(9)]
	temp, wind := 22+r.IntN(8), 5+r.IntN(14)
	price := v.basePrice + 5000*(r.IntN(7)-3)
	demand := 60 + r.IntN(31) - 15
	if highSeason {
		temp += 6
		demand += 12
		price += 10000
	}
	if holiday || weekend {
		demand += 17
		price += 15000
	}
	if weather == "windy" {
		wind += 16
		demand -= 10
	}
	if weather == "rainy" {
		temp -= 5
		demand -= 19
	}
	if d.Month() <= time.March || d.Month() >= time.November {
		temp -= 10
	}
	var campaign *uuid.UUID
	if !weekend && r.IntN(3) == 0 {
		campaign = &campaignID
		price = price * 85 / 100
		demand += 4
	}
	demand -= (price - v.basePrice) / 3000
	status := "completed"
	passengers := max(1, min(v.capacity, (v.capacity*demand+50)/100))
	if !d.Before(today) {
		status = "scheduled"
		ahead := int(d.Sub(today) / (24 * time.Hour))
		passengers = min(v.capacity-1, max(1, v.capacity*(55+r.IntN(17)-3*ahead)/100))
		if d.Equal(today) && v.slug == "prenses-mirac" {
			passengers = min(v.capacity-1, 32)
		}
	}

	created := dates.AddDays(d, -30)
	result, err := tx.Exec(ctx, `INSERT INTO trips
 (id,boat_id,trip_date,capacity_snapshot,current_price_kurus,campaign_id,status,weather_category,temperature_c,wind_kmh,holiday,data_origin,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'synthetic',$12,$12)
 ON CONFLICT(boat_id,trip_date) DO NOTHING`,
		id, boatID, d, v.capacity, price, campaign, status, weather, temp, wind, holiday, created)
	if err != nil || result.RowsAffected() == 0 {
		return err
	}

	batch := &pgx.Batch{}
	attended := 0
	for i := 0; passengers > 0; i++ {
		n := min(passengers, 1+r.IntN(6))
		passengers -= n
		rid := seedID(fmt.Sprintf("%s/%d", key, i))
		bookingDate := dates.AddDays(d, -1-r.IntN(14)).Add(time.Duration(r.IntN(12)+6) * time.Hour)
		source, state := "historical", "completed"
		var count *int
		if status == "completed" {
			actual := n
			if r.IntN(10) == 0 {
				actual--
			}
			if actual == 0 {
				state = "no_show"
			}
			attended += actual
			count = &actual
		} else {
			source = []string{"qr", "phone", "walk_in"}[r.IntN(3)]
			state = "confirmed"
			if bookingDate.After(today) {
				bookingDate = today.Add(-time.Duration(1+r.IntN(120)) * time.Hour)
			}
		}
		batch.Queue(`INSERT INTO reservations
  (id,trip_id,reference,created_at,updated_at,passenger_count,unit_price_kurus,campaign_id,source,status,attended_count)
  VALUES($1,$2,$3,$4,$4,$5,$6,$7,$8,$9,$10)`,
			rid, id, fmt.Sprintf("DEMO-%X", rid[:6]), bookingDate, n, price, campaign, source, state, count)
	}
	if status == "completed" {
		batch.Queue(`INSERT INTO trip_costs(trip_id,fuel_kurus,food_kurus,staff_kurus,other_kurus,updated_at)
  VALUES($1,$2,$3,$4,$5,$6)`, id, (v.capacity*150+r.IntN(1800))*100, attended*(170+r.IntN(65))*100,
			(v.capacity*125+900)*100, (400+r.IntN(1400))*100, d.Add(15*time.Hour))
	}
	return tx.SendBatch(ctx, batch).Close()
}
