// Package seed, demo işletmelerini (her biri tek tekneli), sentetik geçmiş sezonları (gömülü CSV)
// ve önümüzdeki 14 günün rezervasyona açık turlarını tek transaction içinde yükler.
package seed

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"regexp"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekneturu/backend/internal/auth"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/holidays"
	"tekneturu/backend/internal/importer"
	"tekneturu/backend/internal/store"
)

// Sentetik veri setleri scripts/generate_synthetic_dataset.py ile üretilir.
var (
	//go:embed data/bootiq_sentetik_2025_2026.csv
	historyCSV []byte
	//go:embed data/kaya_denizcilik_sentetik_2025_2026.csv
	kayaHistoryCSV []byte
)

const upcomingDays = 14

// KayaOperatorID, ikinci demo işletmesinin sabit kimliği (seed tarafından oluşturulur).
var KayaOperatorID = uuid.MustParse("3b8e5d41-7c2a-4f19-b6d0-8a4e2c9f7d02")

// business, seed'in yüklediği bir demo işletmesi ve onun tek teknesidir.
type business struct {
	operatorID uuid.UUID
	// operatorName boşsa işletme migration ile oluşturulmuştur (varsayılan işletme).
	operatorName string
	boatName     string
	boatSlug     string
	capacity     int
	history      []byte
	// Kış hafta içi turlarında uygulanan demo kampanyası (yüzde); 0 ise kampanya yok.
	winterDiscount int
}

var bootiq = business{
	operatorID: store.DefaultOperatorID,
	boatName:   "Prenses Miraç", boatSlug: "prenses-mirac", capacity: 24,
	history: historyCSV, winterDiscount: 15,
}

var kaya = business{
	operatorID: KayaOperatorID, operatorName: "Kaya Denizcilik",
	boatName: "Deniz Yıldızı", boatSlug: "deniz-yildizi", capacity: 18,
	history: kayaHistoryCSV,
}

// Admin, seed'in oluşturacağı işletme admin hesabı.
type Admin struct {
	Username string
	Password string
}

// Options, seed'in ortam değişkenlerinden aldığı ayarlar.
type Options struct {
	// EnvAdminUsername, ADMIN_USERNAME; aynı adla admin_users hesabı açılmaz.
	EnvAdminUsername string
	// KayaAdmin, ikinci işletmenin admin hesabı (DEMO2_ADMIN_USERNAME/DEMO2_ADMIN_PASSWORD).
	KayaAdmin Admin
}

// Kullanıcı adı biçimi 0003_admin_users migration'ındaki kısıtla eşleşir.
var adminUsernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$`)

func (opts Options) validate() error {
	if opts.KayaAdmin.Password == "" {
		return nil
	}
	if !adminUsernamePattern.MatchString(opts.KayaAdmin.Username) {
		return errors.New("DEMO2_ADMIN_USERNAME 3–64 karakter olmalı; küçük harf veya rakamla başlayıp bitmeli")
	}
	if opts.KayaAdmin.Username == opts.EnvAdminUsername {
		return errors.New("DEMO2_ADMIN_USERNAME ile ADMIN_USERNAME farklı olmalı")
	}
	if len(opts.KayaAdmin.Password) > 72 {
		return errors.New("DEMO2_ADMIN_PASSWORD en fazla 72 bayt olabilir")
	}
	return nil
}

func (b business) seedID(key string) uuid.UUID {
	return uuid.NewSHA1(b.operatorID, []byte("synthetic/"+key))
}

// Run yalnız eksik kayıtları ekler. Mevcut rezervasyonlar, düzenlemeler ve iptaller korunur.
func Run(ctx context.Context, pool *pgxpool.Pool, today time.Time, opts Options) error {
	if err := opts.validate(); err != nil {
		return err
	}
	today = dates.Date(today.Year(), today.Month(), today.Day())
	list := []business{bootiq, kaya}
	parsed := make([][]importer.Row, len(list))
	for i, b := range list {
		rows, err := importer.Parse(bytes.NewReader(b.history))
		if err != nil {
			return fmt.Errorf("%s gömülü veri seti: %w", b.boatSlug, err)
		}
		parsed[i] = rows
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(727274002)"); err != nil {
			return err
		}
		for i, b := range list {
			if err := b.load(ctx, tx, parsed[i], today); err != nil {
				return fmt.Errorf("%s: %w", b.boatSlug, err)
			}
		}
		return loadKayaAdmin(ctx, tx, opts.KayaAdmin)
	})
}

func (b business) load(ctx context.Context, tx pgx.Tx, rows []importer.Row, today time.Time) error {
	if b.operatorName != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO operators(id,name,created_at) VALUES($1,$2,$3) ON CONFLICT(id) DO NOTHING`,
			b.operatorID, b.operatorName, dates.Date(2024, time.January, 1)); err != nil {
			return err
		}
	}
	boatID := b.seedID(b.boatSlug)
	_, err := tx.Exec(ctx, `INSERT INTO boats(id,operator_id,name,slug,capacity,created_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(id) DO NOTHING`,
		boatID, b.operatorID, b.boatName, b.boatSlug, b.capacity, dates.Date(2024, time.January, 1))
	if err != nil {
		return err
	}
	capacity := b.capacity
	// Slug başka bir işletmenin teknesine aitse onun kayıtlarına veri eklenmez.
	err = tx.QueryRow(ctx, `SELECT capacity FROM boats WHERE id=$1 AND operator_id=$2 AND slug=$3`,
		boatID, b.operatorID, b.boatSlug).Scan(&capacity)
	if err != nil {
		return fmt.Errorf("%s teknesi: %w", b.boatSlug, err)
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
	slog.Info("Geçmiş turlar yüklendi", "tekne", b.boatSlug, "eklenen", res.Inserted, "atlanan", res.Skipped)
	return b.loadUpcoming(ctx, tx, boatID, capacity, rows, today)
}

func loadKayaAdmin(ctx context.Context, tx pgx.Tx, a Admin) error {
	if a.Password == "" {
		slog.Info("Kaya Denizcilik admin hesabını oluşturmak veya güncellemek için DEMO2_ADMIN_PASSWORD tanımlayın.")
		return nil
	}

	id := kaya.seedID("admin")
	var username, hash string
	err := tx.QueryRow(ctx, `SELECT username, password_hash FROM admin_users WHERE id=$1 AND operator_id=$2`,
		id, kaya.operatorID).Scan(&username, &hash)
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	passwordOK := exists && auth.VerifyPassword(hash, a.Password)
	if passwordOK && username == a.Username {
		return nil
	}
	if !passwordOK {
		hash, err = auth.HashPassword(a.Password)
		if err != nil {
			return fmt.Errorf("Kaya Denizcilik admin parolası: %w", err)
		}
	}
	result, err := tx.Exec(ctx, `INSERT INTO admin_users(id,operator_id,username,password_hash) VALUES($1,$2,$3,$4)
 ON CONFLICT(id) DO UPDATE SET username=excluded.username,password_hash=excluded.password_hash
 WHERE admin_users.operator_id=excluded.operator_id`, id, kaya.operatorID, a.Username, hash)
	if err != nil {
		return fmt.Errorf("Kaya Denizcilik admin hesabı: %w", err)
	}
	if result.RowsAffected() == 0 {
		return errors.New("Kaya Denizcilik admin hesabının kimliği başka bir işletmeye ait")
	}
	return nil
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

func (b business) loadUpcoming(ctx context.Context, tx pgx.Tx, boatID uuid.UUID, capacity int, rows []importer.Row, today time.Time) error {
	end := dates.AddDays(today, upcomingDays-1)
	var campaignID *uuid.UUID
	for d := today; !d.After(end); d = dates.AddDays(d, 1) {
		weekday := dates.DayType(d) == dates.Weekday && !holidays.IsHoliday(d)
		price := referencePrice(rows, d)
		var campaign *uuid.UUID
		if b.winterDiscount > 0 && weekday && dates.Season(d) == dates.SeasonLow {
			if campaignID == nil {
				id := b.seedID(fmt.Sprintf("campaign/winter-weekday/%s", dates.Format(today)))
				_, err := tx.Exec(ctx, `INSERT INTO campaigns(id,boat_id,name,kind,discount_percent,start_date,end_date,created_at)
 VALUES($1,$2,'Kış hafta içi indirimi','weekday_discount',$3,$4,$5,$6) ON CONFLICT(id) DO NOTHING`,
					id, boatID, b.winterDiscount, today, end, today)
				if err != nil {
					return err
				}
				campaignID = &id
			}
			campaign = campaignID
			price = roundTo(price*int64(100-b.winterDiscount)/100, 5000)
		}
		if err := b.loadUpcomingTrip(ctx, tx, boatID, capacity, d, today, price, campaign); err != nil {
			return fmt.Errorf("%s: %w", dates.Format(d), err)
		}
	}
	return nil
}

func (b business) loadUpcomingTrip(ctx context.Context, tx pgx.Tx, boatID uuid.UUID, capacity int, d, today time.Time, price int64, campaign *uuid.UUID) error {
	key := fmt.Sprintf("%s/%s", b.boatSlug, dates.Format(d))
	id := b.seedID(key)
	r := rand.New(rand.NewPCG(binary.BigEndian.Uint64(id[:8]), binary.BigEndian.Uint64(id[8:])))
	result, err := tx.Exec(ctx, `INSERT INTO trips
 (id,boat_id,trip_date,capacity_snapshot,current_price_kurus,campaign_id,status,holiday,data_origin,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,'scheduled',$7,'synthetic',$8,$8)
 ON CONFLICT(boat_id,trip_date) DO NOTHING`,
		id, boatID, d, capacity, price, campaign, holidays.IsHoliday(d), dates.AddDays(today, -30))
	if err != nil || result.RowsAffected() == 0 {
		return err
	}

	// Yakın günler daha dolu; doluluk oranı sezona göre ölçeklenir.
	ahead := int(d.Sub(today) / (24 * time.Hour))
	baseShare := 58
	switch dates.Season(d) {
	case dates.SeasonLow:
		baseShare = 34
	case dates.SeasonMid:
		baseShare = 46
	}
	share := baseShare - 3*ahead + r.IntN(9)
	if dates.DayType(d) == dates.Weekend {
		share += 12
	}
	passengers := min(capacity-2, max(1, capacity*share/100))
	batch := &pgx.Batch{}
	for i := 0; passengers > 0; i++ {
		n := min(passengers, 1+r.IntN(5))
		passengers -= n
		rid := b.seedID(fmt.Sprintf("%s/%d", key, i))
		booked := today.Add(-time.Duration(2+r.IntN(240)) * time.Hour)
		source := []string{"qr", "qr", "phone", "walk_in"}[r.IntN(4)]
		batch.Queue(`INSERT INTO reservations
 (id,trip_id,reference,created_at,updated_at,passenger_count,unit_price_kurus,campaign_id,source,status)
 VALUES($1,$2,$3,$4,$4,$5,$6,$7,$8,'confirmed')`,
			rid, id, fmt.Sprintf("DEMO-%X", rid[:6]), booked, n, price, campaign, source)
	}
	return tx.SendBatch(ctx, batch).Close()
}
