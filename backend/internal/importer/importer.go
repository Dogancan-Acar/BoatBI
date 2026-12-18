// Package importer, tamamlanmış tur geçmişini CSV'den okuyup bir teknenin kayıtlarına ekler.
//
// Beklenen kolonlar (Türkçe başlıklar, UTF-8, isteğe bağlı BOM; ayraç virgül veya noktalı virgül —
// noktalı virgüllü dosyada para alanlarında ondalık virgül de kabul edilir: 1050,50):
//
//	Zorunlu: Tarih, Tekne_Kapasitesi, Satilan_Bilet, Bilet_Fiyati_TL
//	İsteğe bağlı: Kampanya, Kampanya_Indirim_Yuzde, Hava_Kategorisi, Resmi_Tatil,
//	              Yakit_Gideri_TL, Yemek_Gideri_TL, Personel_Gideri_TL, Diger_Gider_TL, Veri_Turu
//
// Diğer kolonlar (Gelir_TL, Doluluk_Orani, Tahmini_Tur_Kari_TL ...) okunmaz; bu değerler
// uygulamada kayıtlardan yeniden hesaplanır. İçe aktarma tekrar çalıştırılabilir: aynı teknede
// zaten turu olan tarihler atlanır, mevcut kayıtlar değiştirilmez.
package importer

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/holidays"
)

// Row, CSV'deki tek bir tamamlanmış tur.
type Row struct {
	Line        int
	Date        time.Time
	Capacity    int
	Sold        int
	PriceKurus  int64
	Campaign    string // boşsa kampanyasız
	DiscountPct int
	Weather     *string
	Holiday     bool
	Costs       *Costs // dört gider kolonu da yoksa nil (kâr bilinmiyor)
	Synthetic   bool
}

// Costs, tur giderleri (kuruş).
type Costs struct {
	Fuel, Food, Staff, Other int64
}

// Result, içe aktarma özetidir.
type Result struct {
	Inserted int
	Skipped  int
}

var weatherCodes = map[string]string{
	"güneşli":         "sunny",
	"parçalı bulutlu": "partly_cloudy",
	"bulutlu":         "cloudy",
	"rüzgarlı":        "windy",
	"yağmurlu":        "rainy",
}

var costColumns = []string{"Yakit_Gideri_TL", "Yemek_Gideri_TL", "Personel_Gideri_TL", "Diger_Gider_TL"}

// RequiredColumns ve OptionalColumns, desteklenen CSV başlıklarıdır (şablon için de kullanılır).
var (
	RequiredColumns = []string{"Tarih", "Tekne_Kapasitesi", "Satilan_Bilet", "Bilet_Fiyati_TL"}
	OptionalColumns = []string{"Kampanya", "Kampanya_Indirim_Yuzde", "Hava_Kategorisi", "Resmi_Tatil",
		"Yakit_Gideri_TL", "Yemek_Gideri_TL", "Personel_Gideri_TL", "Diger_Gider_TL", "Veri_Turu"}
)

// Options, Parse davranışını ayarlar.
type Options struct {
	// Before sıfır değilse, tarihi Before ve sonrasında olan satırlar reddedilir
	// (ör. bugün: yalnız geçmiş turlar yüklenebilir).
	Before time.Time
	// MaxRows sıfırsa satır sayısı sınırsızdır.
	MaxRows int
}

// Parse, CSV'yi okur ve satırları doğrular. Hatalar satır numarasıyla döner.
func Parse(r io.Reader) ([]Row, error) { return ParseWith(r, Options{}) }

// ParseWith, Parse ile aynıdır; ek olarak opt kurallarını uygular.
func ParseWith(r io.Reader, opt Options) ([]Row, error) {
	br := bufio.NewReader(r)
	first, err := br.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("başlık satırı okunamadı: %w", err)
	}
	first = strings.TrimPrefix(first, "\ufeff")
	var commas, semicolons int
	quoted := false
	for _, c := range first {
		if c == '"' {
			quoted = !quoted
		}
		if quoted {
			continue
		}
		switch c {
		case ',':
			commas++
		case ';':
			semicolons++
		}
	}
	semicolon := semicolons > commas
	cr := csv.NewReader(io.MultiReader(strings.NewReader(first), br))
	cr.FieldsPerRecord = -1
	if semicolon {
		cr.Comma = ';'
	}
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("başlık satırı okunamadı: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimSpace(h)] = i
	}
	for _, req := range RequiredColumns {
		if _, ok := col[req]; !ok {
			return nil, fmt.Errorf("zorunlu kolon eksik: %s", req)
		}
	}
	hasCosts := true
	for _, c := range costColumns {
		if _, ok := col[c]; !ok {
			hasCosts = false
		}
	}

	var rows []Row
	seen := map[string]int{}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var parseErr *csv.ParseError
			if errors.As(err, &parseErr) {
				return nil, fmt.Errorf("satır %d: %w", parseErr.StartLine, err)
			}
			return nil, err
		}
		if opt.MaxRows > 0 && len(rows) == opt.MaxRows {
			return nil, fmt.Errorf("tek seferde en fazla %d satır yüklenebilir; dosyayı bölün", opt.MaxRows)
		}
		line, _ := cr.FieldPos(0)
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		row, err := parseRow(line, get, hasCosts, col, semicolon)
		if err != nil {
			return nil, fmt.Errorf("satır %d: %w", line, err)
		}
		key := dates.Format(row.Date)
		if !opt.Before.IsZero() && !row.Date.Before(opt.Before) {
			return nil, fmt.Errorf("satır %d: %s bugün veya gelecekte; yalnız geçmiş turlar yüklenebilir", line, key)
		}
		if prev, dup := seen[key]; dup {
			return nil, fmt.Errorf("satır %d: %s tarihi satır %d ile tekrar ediyor (teknede günde tek tur)", line, key, prev)
		}
		seen[key] = line
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, errors.New("CSV'de veri satırı yok")
	}
	return rows, nil
}

func parseRow(line int, get func(string) string, hasCosts bool, col map[string]int, decimalComma bool) (Row, error) {
	row := Row{Line: line}
	var err error
	date := get("Tarih")
	if row.Date, err = dates.Parse(date); err != nil {
		if row.Date, err = time.Parse("2.1.2006", date); err != nil {
			return row, fmt.Errorf("Tarih YYYY-AA-GG veya GG.AA.YYYY olmalı: %q", date)
		}
	}
	if row.Date.Year() < 2000 {
		return row, fmt.Errorf("Tarih 2000 yılından önce olamaz: %q", get("Tarih"))
	}
	if row.Capacity, err = strconv.Atoi(get("Tekne_Kapasitesi")); err != nil || row.Capacity < 1 || row.Capacity > 500 {
		return row, fmt.Errorf("Tekne_Kapasitesi 1–500 arası tam sayı olmalı: %q", get("Tekne_Kapasitesi"))
	}
	if row.Sold, err = strconv.Atoi(get("Satilan_Bilet")); err != nil || row.Sold < 0 || row.Sold > row.Capacity {
		return row, fmt.Errorf("Satilan_Bilet 0 ile kapasite arasında olmalı: %q", get("Satilan_Bilet"))
	}
	if row.PriceKurus, err = parseTL(get("Bilet_Fiyati_TL"), decimalComma); err != nil {
		return row, fmt.Errorf("Bilet_Fiyati_TL: %w", err)
	}

	if c := get("Kampanya"); c != "" && !strings.EqualFold(c, "Yok") {
		row.Campaign = c
		if s := get("Kampanya_Indirim_Yuzde"); s != "" {
			if row.DiscountPct, err = strconv.Atoi(s); err != nil || row.DiscountPct < 0 || row.DiscountPct > 100 {
				return row, fmt.Errorf("Kampanya_Indirim_Yuzde 0–100 olmalı: %q", s)
			}
		}
	}

	if w := get("Hava_Kategorisi"); w != "" {
		code, ok := weatherCodes[strings.ToLower(w)]
		if !ok {
			return row, fmt.Errorf("bilinmeyen Hava_Kategorisi %q (Güneşli, Parçalı bulutlu, Bulutlu, Rüzgarlı, Yağmurlu)", w)
		}
		row.Weather = &code
	}

	if _, ok := col["Resmi_Tatil"]; ok {
		switch strings.ToLower(get("Resmi_Tatil")) {
		case "evet":
			row.Holiday = true
		case "hayır", "hayir", "":
		default:
			return row, fmt.Errorf("Resmi_Tatil Evet/Hayır olmalı: %q", get("Resmi_Tatil"))
		}
	} else {
		row.Holiday = holidays.IsHoliday(row.Date)
	}

	if hasCosts {
		var v [4]int64
		for i, c := range costColumns {
			if v[i], err = parseTL(get(c), decimalComma); err != nil {
				return row, fmt.Errorf("%s: %w", c, err)
			}
		}
		row.Costs = &Costs{Fuel: v[0], Food: v[1], Staff: v[2], Other: v[3]}
	}

	row.Synthetic = strings.Contains(strings.ReplaceAll(strings.ToUpper(get("Veri_Turu")), "İ", "I"), "SENTETIK")
	return row, nil
}

// parseTL, "1050" veya "1050.50" biçimindeki TL değerini kuruşa çevirir. decimalComma ise
// (noktalı virgüllü CSV) "1050,50" ve "1.050,50" da kabul edilir.
func parseTL(s string, decimalComma bool) (int64, error) {
	v := s
	if decimalComma && strings.Contains(v, ",") {
		v = strings.ReplaceAll(strings.ReplaceAll(v, ".", ""), ",", ".")
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || math.IsInf(f, 0) || math.IsNaN(f) || f > 1e9 {
		if decimalComma {
			return 0, fmt.Errorf("negatif olmayan sayı olmalı (ör. 1050 veya 1050,50): %q", s)
		}
		return 0, fmt.Errorf("negatif olmayan sayı olmalı (ör. 1050 veya 1050.50): %q", s)
	}
	return int64(math.Round(f * 100)), nil
}

// Load, satırları verilen teknenin tamamlanmış turları olarak ekler. Kimlikler tekne ve
// tarihten türetildiği için aynı CSV ikinci kez yüklendiğinde kayıt çoğalmaz.
func Load(ctx context.Context, tx pgx.Tx, boatID uuid.UUID, rows []Row) (Result, error) {
	var res Result
	campaigns, err := loadCampaigns(ctx, tx, boatID, rows)
	if err != nil {
		return res, err
	}
	for _, row := range rows {
		inserted, err := loadTrip(ctx, tx, boatID, row, campaigns)
		if err != nil {
			return res, fmt.Errorf("satır %d (%s): %w", row.Line, dates.Format(row.Date), err)
		}
		if inserted {
			res.Inserted++
		} else {
			res.Skipped++
		}
	}
	return res, nil
}

type campaignKey struct {
	name string
	year int
}

func id(boatID uuid.UUID, key string) uuid.UUID {
	return uuid.NewSHA1(boatID, []byte("import/"+key))
}

func campaignKind(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "hafta içi"):
		return "weekday_discount"
	case strings.Contains(n, "erken"):
		return "early_booking"
	case strings.Contains(n, "grup"):
		return "group"
	default:
		return "other"
	}
}

// loadCampaigns, her (kampanya adı, yıl) için kampanyanın görüldüğü tarih aralığını kapsayan
// bir kayıt oluşturur.
func loadCampaigns(ctx context.Context, tx pgx.Tx, boatID uuid.UUID, rows []Row) (map[campaignKey]uuid.UUID, error) {
	type span struct {
		start, end time.Time
		pct        int
	}
	spans := map[campaignKey]*span{}
	var order []campaignKey
	for _, r := range rows {
		if r.Campaign == "" {
			continue
		}
		k := campaignKey{r.Campaign, r.Date.Year()}
		s, ok := spans[k]
		if !ok {
			spans[k] = &span{r.Date, r.Date, r.DiscountPct}
			order = append(order, k)
			continue
		}
		if r.Date.Before(s.start) {
			s.start = r.Date
		}
		if r.Date.After(s.end) {
			s.end = r.Date
		}
	}
	out := map[campaignKey]uuid.UUID{}
	for _, k := range order {
		s := spans[k]
		cid := id(boatID, fmt.Sprintf("campaign/%s/%d", k.name, k.year))
		name := fmt.Sprintf("%s %d", k.name, k.year)
		if len([]rune(name)) > 80 {
			name = string([]rune(name)[:80])
		}
		_, err := tx.Exec(ctx, `INSERT INTO campaigns(id,boat_id,name,kind,discount_percent,start_date,end_date,created_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(id) DO UPDATE
 SET start_date = LEAST(campaigns.start_date, EXCLUDED.start_date),
     end_date = GREATEST(campaigns.end_date, EXCLUDED.end_date)
 WHERE EXCLUDED.start_date < campaigns.start_date OR EXCLUDED.end_date > campaigns.end_date`,
			cid, boatID, name, campaignKind(k.name), s.pct, s.start, s.end, dates.AddDays(s.start, -14))
		if err != nil {
			return nil, fmt.Errorf("kampanya %q: %w", name, err)
		}
		out[k] = cid
	}
	return out, nil
}

func loadTrip(ctx context.Context, tx pgx.Tx, boatID uuid.UUID, row Row, campaigns map[campaignKey]uuid.UUID) (bool, error) {
	day := dates.Format(row.Date)
	tripID := id(boatID, "trip/"+day)
	var campaign *uuid.UUID
	if row.Campaign != "" {
		c := campaigns[campaignKey{row.Campaign, row.Date.Year()}]
		campaign = &c
	}
	origin := "real"
	if row.Synthetic {
		origin = "synthetic"
	}
	created := dates.AddDays(row.Date, -30)
	result, err := tx.Exec(ctx, `INSERT INTO trips
 (id,boat_id,trip_date,capacity_snapshot,current_price_kurus,campaign_id,status,weather_category,holiday,data_origin,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,'completed',$7,$8,$9,$10,$10)
 ON CONFLICT(boat_id,trip_date) DO NOTHING`,
		tripID, boatID, row.Date, row.Capacity, row.PriceKurus, campaign, row.Weather, row.Holiday, origin, created)
	if err != nil {
		return false, err
	}
	if result.RowsAffected() == 0 {
		return false, nil
	}

	// Satılan bileti 1–6 kişilik geçmiş rezervasyonlara böl (tur kimliğinden türetilen tohumla).
	r := rand.New(rand.NewPCG(binary.BigEndian.Uint64(tripID[:8]), binary.BigEndian.Uint64(tripID[8:])))
	batch := &pgx.Batch{}
	remaining := row.Sold
	for i := 0; remaining > 0; i++ {
		n := min(remaining, 1+r.IntN(6))
		remaining -= n
		rid := id(boatID, fmt.Sprintf("reservation/%s/%d", day, i))
		booked := dates.AddDays(row.Date, -1-r.IntN(21)).Add(time.Duration(6+r.IntN(12)) * time.Hour)
		batch.Queue(`INSERT INTO reservations
 (id,trip_id,reference,created_at,updated_at,passenger_count,unit_price_kurus,campaign_id,source,status,attended_count)
 VALUES($1,$2,$3,$4,$4,$5,$6,$7,'historical','completed',$5)`,
			rid, tripID, fmt.Sprintf("HIST-%X", rid[:6]), booked, n, row.PriceKurus, campaign)
	}
	if c := row.Costs; c != nil {
		batch.Queue(`INSERT INTO trip_costs(trip_id,fuel_kurus,food_kurus,staff_kurus,other_kurus,updated_at)
 VALUES($1,$2,$3,$4,$5,$6)`, tripID, c.Fuel, c.Food, c.Staff, c.Other, row.Date.Add(18*time.Hour))
	}
	return true, tx.SendBatch(ctx, batch).Close()
}
