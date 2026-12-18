// Package seed, demo işletmesinin tek teknesini, sentetik geçmiş sezonları (gömülü CSV) ve
// önümüzdeki 14 günün rezervasyona açık turlarını tek transaction içinde yükler.
package seed

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/holidays"
	"tekneturu/backend/internal/importer"
	"tekneturu/backend/internal/store"
)

// Sentetik veri seti scripts/generate_synthetic_dataset.py ile üretilir.
//
//go:embed data/bootiq_sentetik_2025_2026.csv
var historyCSV []byte

const (
	boatName     = "Prenses Miraç"
	boatSlug     = "prenses-mirac"
	boatCapacity = 24
	upcomingDays = 14
	// Kış hafta içi turlarında uygulanan demo kampanyası.
	winterDiscount = 15
)

func seedID(key string) uuid.UUID {
	return uuid.NewSHA1(store.DefaultOperatorID, []byte("synthetic/"+key))
}

// Run yalnız eksik kayıtları ekler. Mevcut rezervasyonlar, düzenlemeler ve iptaller korunur.
func Run(ctx context.Context, pool *pgxpool.Pool, today time.Time) error {
	today = dates.Date(today.Year(), today.Month(), today.Day())
	rows, err := importer.Parse(bytes.NewReader(historyCSV))
	if err != nil {
		return fmt.Errorf("gömülü veri seti: %w", err)
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(727274002)"); err != nil {
			return err
		}
		boatID := seedID(boatSlug)
		_, err := tx.Exec(ctx, `INSERT INTO boats(id,operator_id,name,slug,capacity,created_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(id) DO NOTHING`,
			boatID, store.DefaultOperatorID, boatName, boatSlug, boatCapacity, dates.Date(2024, time.January, 1))
		if err != nil {
			return err
		}
		capacity := boatCapacity
		// Slug başka bir işletmenin teknesine aitse onun kayıtlarına veri eklenmez.
		err = tx.QueryRow(ctx, `SELECT capacity FROM boats WHERE id=$1 AND operator_id=$2 AND slug=$3`,
			boatID, store.DefaultOperatorID, boatSlug).Scan(&capacity)
		if err != nil {
			return fmt.Errorf("%s teknesi: %w", boatSlug, err)
		}

		// Bugün ve sonrasındaki satırlar geçmiş sayılmaz; bu günler rezervasyona açık turlardır.
		var history []importer.Row
		for _, r := range rows {
			if r.Date.Before(today) {
				history = append(history, r)
			}
		}
		res, err := importer.Load(ctx, tx, boatID, history)
		if err != nil {
			return err
		}
		slog.Info("Geçmiş turlar yüklendi", "eklenen", res.Inserted, "atlanan", res.Skipped)
		return loadUpcoming(ctx, tx, boatID, capacity, rows, today)
	})
}

// referencePrice, hedef günün sezon ve gün tipindeki son yıl medyan fiyatını (50 TL'ye yuvarlı) döndürür.
func referencePrice(rows []importer.Row, d time.Time) int64 {
	var prices []int64
	latest := 0
	for _, r := range rows {
		if dates.Season(r.Date) == dates.Season(d) && dates.DayType(r.Date) == dates.DayType(d) && r.Campaign == "" {
			if y := r.Date.Year(); y > latest {
				latest, prices = y, nil
			}
			if r.Date.Year() == latest {
				prices = append(prices, r.PriceKurus)
			}
		}
	}
	if len(prices) == 0 {
		return 120000
	}
	sort.Slice(prices, func(i, j int) bool { return prices[i] < prices[j] })
	return roundTo(prices[len(prices)/2], 5000)
}

func roundTo(v, step int64) int64 { return (v + step/2) / step * step }

func loadUpcoming(ctx context.Context, tx pgx.Tx, boatID uuid.UUID, capacity int, rows []importer.Row, today time.Time) error {
	end := dates.AddDays(today, upcomingDays-1)
	var campaignID *uuid.UUID
	for d := today; !d.After(end); d = dates.AddDays(d, 1) {
		weekday := dates.DayType(d) == dates.Weekday && !holidays.IsHoliday(d)
		price := referencePrice(rows, d)
		var campaign *uuid.UUID
		if weekday && dates.Season(d) == dates.SeasonLow {
			if campaignID == nil {
				id := seedID(fmt.Sprintf("campaign/winter-weekday/%s", dates.Format(today)))
				_, err := tx.Exec(ctx, `INSERT INTO campaigns(id,boat_id,name,kind,discount_percent,start_date,end_date,created_at)
 VALUES($1,$2,'Kış hafta içi indirimi','weekday_discount',$3,$4,$5,$6) ON CONFLICT(id) DO NOTHING`,
					id, boatID, winterDiscount, today, end, today)
				if err != nil {
					return err
				}
				campaignID = &id
			}
			campaign = campaignID
			price = roundTo(price*(100-winterDiscount)/100, 5000)
		}
		if err := loadUpcomingTrip(ctx, tx, boatID, capacity, d, today, price, campaign); err != nil {
			return fmt.Errorf("%s: %w", dates.Format(d), err)
		}
	}
	return nil
}

func loadUpcomingTrip(ctx context.Context, tx pgx.Tx, boatID uuid.UUID, capacity int, d, today time.Time, price int64, campaign *uuid.UUID) error {
	key := fmt.Sprintf("%s/%s", boatSlug, dates.Format(d))
	id := seedID(key)
	r := rand.New(rand.NewPCG(binary.BigEndian.Uint64(id[:8]), binary.BigEndian.Uint64(id[8:])))
	result, err := tx.Exec(ctx, `INSERT INTO trips
 (id,boat_id,trip_date,capacity_snapshot,current_price_kurus,campaign_id,status,holiday,data_origin,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,'scheduled',$7,'synthetic',$8,$8)
 ON CONFLICT(boat_id,trip_date) DO NOTHING`,
		id, boatID, d, capacity, price, campaign, holidays.IsHoliday(d), dates.AddDays(today, -30))
	if err != nil || result.RowsAffected() == 0 {
		return err
	}

	// Yakın günler daha dolu; bugünün turu panelde "x / 24 kişi" örneğini gösterir.
	ahead := int(d.Sub(today) / (24 * time.Hour))
	share := 58 - 4*ahead + r.IntN(13)
	if dates.DayType(d) == dates.Weekend {
		share += 12
	}
	passengers := min(capacity-2, max(1, capacity*share/100))
	batch := &pgx.Batch{}
	for i := 0; passengers > 0; i++ {
		n := min(passengers, 1+r.IntN(5))
		passengers -= n
		rid := seedID(fmt.Sprintf("%s/%d", key, i))
		booked := today.Add(-time.Duration(2+r.IntN(240)) * time.Hour)
		source := []string{"qr", "qr", "phone", "walk_in"}[r.IntN(4)]
		batch.Queue(`INSERT INTO reservations
 (id,trip_id,reference,created_at,updated_at,passenger_count,unit_price_kurus,campaign_id,source,status)
 VALUES($1,$2,$3,$4,$4,$5,$6,$7,$8,'confirmed')`,
			rid, id, fmt.Sprintf("DEMO-%X", rid[:6]), booked, n, price, campaign, source)
	}
	return tx.SendBatch(ctx, batch).Close()
}
