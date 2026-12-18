// Package analytics, KPI ve tahmin hesaplarını yapar. Tüm rakamların kaynağı bu pakettir;
// AI yalnız buradaki sonuçları yorumlar.
package analytics

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
)

type DateRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type NextTrip struct {
	TripID             uuid.UUID `json:"trip_id"`
	BoatID             uuid.UUID `json:"boat_id"`
	BoatName           string    `json:"boat_name"`
	TripDate           string    `json:"trip_date"`
	Capacity           int       `json:"capacity"`
	ReservedPassengers int       `json:"reserved_passengers"`
	Remaining          int       `json:"remaining"`
	OccupancyPct       *float64  `json:"occupancy_pct"`
	UnitPriceKurus     int64     `json:"unit_price_kurus"`
}

type Upcoming struct {
	TripCount            int      `json:"trip_count"`
	Capacity             int      `json:"capacity"`
	ReservedPassengers   int      `json:"reserved_passengers"`
	ExpectedOccupancyPct *float64 `json:"expected_occupancy_pct"`
	BookedAmountKurus    int64    `json:"booked_amount_kurus"`
}

type Completed struct {
	TripCount              int      `json:"trip_count"`
	Capacity               int      `json:"capacity"`
	AttendedPassengers     *int     `json:"attended_passengers"`
	RealizedOccupancyPct   *float64 `json:"realized_occupancy_pct"`
	RevenueKurus           *int64   `json:"revenue_kurus"`
	CostKurus              *int64   `json:"cost_kurus"`
	ProfitKurus            *int64   `json:"profit_kurus"`
	TripsMissingCosts      int      `json:"trips_missing_costs"`
	TripsMissingAttendance int      `json:"trips_missing_attendance"`
}

type Month struct {
	Month        string   `json:"month"`
	TripCount    int      `json:"trip_count"`
	Capacity     int      `json:"capacity"`
	Passengers   *int     `json:"passengers"`
	OccupancyPct *float64 `json:"occupancy_pct"`
	RevenueKurus *int64   `json:"revenue_kurus"`
	CostKurus    *int64   `json:"cost_kurus"`
	ProfitKurus  *int64   `json:"profit_kurus"`
}

type DayTypeRow struct {
	DayType           string   `json:"day_type"`
	TripCount         int      `json:"trip_count"`
	AvgOccupancyPct   *float64 `json:"avg_occupancy_pct"`
	AvgUnitPriceKurus *int64   `json:"avg_unit_price_kurus"`
	RevenueKurus      *int64   `json:"revenue_kurus"`
	ProfitKurus       *int64   `json:"profit_kurus"`
}

type CampaignRow struct {
	CampaignID        *uuid.UUID `json:"campaign_id"`
	Name              string     `json:"name"`
	TripCount         int        `json:"trip_count"`
	AvgOccupancyPct   *float64   `json:"avg_occupancy_pct"`
	AvgUnitPriceKurus *int64     `json:"avg_unit_price_kurus"`
	AvgProfitKurus    *int64     `json:"avg_profit_kurus"`
}

type WeatherRow struct {
	Category        string   `json:"category"`
	TripCount       int      `json:"trip_count"`
	AvgOccupancyPct *float64 `json:"avg_occupancy_pct"`
}

type PriceBand struct {
	MinKurus        int64    `json:"min_kurus"`
	MaxKurus        int64    `json:"max_kurus"`
	TripCount       int      `json:"trip_count"`
	AvgOccupancyPct *float64 `json:"avg_occupancy_pct"`
	AvgRevenueKurus *int64   `json:"avg_revenue_kurus"`
}

type Overview struct {
	DataOrigin string        `json:"data_origin"`
	Range      DateRange     `json:"range"`
	NextTrip   *NextTrip     `json:"next_trip"`
	Upcoming   Upcoming      `json:"upcoming"`
	Completed  Completed     `json:"completed"`
	Monthly    []Month       `json:"monthly"`
	DayTypes   []DayTypeRow  `json:"day_types"`
	Campaigns  []CampaignRow `json:"campaigns"`
	Weather    []WeatherRow  `json:"weather"`
	PriceBands []PriceBand   `json:"price_bands"`
	Warnings   []string      `json:"warnings"`
}

const (
	PriceBandWidthKurus = int64(20_000) // 200 TL
	SyntheticWarning    = "Geçmiş veriler sentetiktir."
	minReliableTrips    = 5
)

type OverviewInput struct {
	Trips    []domain.Trip // aralıktaki turlar (iptal edilenler hesaplamadan çıkarılır)
	NextTrip *domain.Trip
	Today    time.Time
	From, To time.Time
}

// agg, tamamlanmış turlar için toplulaştırma. Bilinmeyen değerler 0 sayılmaz.
type agg struct {
	trips       int
	capacity    int
	knownTrips  int // katılımı tam olan tur sayısı
	attended    int
	revenue     int64
	costTrips   int
	cost        int64
	profitTrips int
	profit      int64
	priceSum    int64
}

func (a *agg) add(t domain.Trip) {
	a.trips++
	a.capacity += t.Capacity
	a.priceSum += t.UnitPriceKurus
	if att := t.AttendedPassengers(); att != nil {
		a.knownTrips++
		a.attended += *att
		a.revenue += *t.RealizedRevenue()
	}
	if t.Costs != nil {
		a.costTrips++
		a.cost += t.Costs.Total()
	}
	if p := t.Profit(); p != nil {
		a.profitTrips++
		a.profit += *p
	}
}

// occupancy = toplam katılan / toplam kapasite (yüzdelerin basit ortalaması değil).
func (a agg) occupancy() *float64 {
	if a.knownTrips != a.trips {
		return nil
	}
	return pct(float64(a.attended), float64(a.capacity))
}

func (a agg) attendedPtr() *int {
	if a.trips == 0 || a.knownTrips != a.trips {
		return nil
	}
	v := a.attended
	return &v
}

func (a agg) revenuePtr() *int64 {
	if a.trips == 0 || a.knownTrips != a.trips {
		return nil
	}
	v := a.revenue
	return &v
}

func (a agg) costPtr() *int64 {
	if a.trips == 0 || a.costTrips != a.trips {
		return nil
	}
	v := a.cost
	return &v
}

func (a agg) profitPtr() *int64 {
	if a.trips == 0 || a.profitTrips != a.trips {
		return nil
	}
	v := a.profit
	return &v
}

func (a agg) avgPrice() *int64 {
	if a.trips == 0 {
		return nil
	}
	v := int64(math.Round(float64(a.priceSum) / float64(a.trips)))
	return &v
}

func (a agg) avgProfit() *int64 {
	if a.trips == 0 || a.profitTrips != a.trips {
		return nil
	}
	v := int64(math.Round(float64(a.profit) / float64(a.profitTrips)))
	return &v
}

func (a agg) avgRevenue() *int64 {
	if a.trips == 0 || a.knownTrips != a.trips {
		return nil
	}
	v := int64(math.Round(float64(a.revenue) / float64(a.knownTrips)))
	return &v
}

func pct(num, den float64) *float64 {
	if den <= 0 {
		return nil
	}
	v := Round1(num / den * 100)
	return &v
}

func Round1(v float64) float64 { return math.Round(v*10) / 10 }

// DataOrigin, turların kaynağını özetler: synthetic | real | mixed.
func DataOrigin(trips []domain.Trip) string {
	synthetic, real := false, false
	for _, t := range trips {
		if t.DataOrigin == domain.OriginSynthetic {
			synthetic = true
		} else {
			real = true
		}
	}
	switch {
	case synthetic && real:
		return "mixed"
	case synthetic:
		return domain.OriginSynthetic
	default:
		return domain.OriginReal
	}
}

func ToNextTrip(t *domain.Trip) *NextTrip {
	if t == nil {
		return nil
	}
	return &NextTrip{
		TripID: t.ID, BoatID: t.BoatID, BoatName: t.BoatName, TripDate: dates.Format(t.TripDate),
		Capacity: t.Capacity, ReservedPassengers: t.ReservedPassengers, Remaining: t.Remaining(),
		OccupancyPct:   pct(float64(t.ReservedPassengers), float64(t.Capacity)),
		UnitPriceKurus: t.UnitPriceKurus,
	}
}

func BuildOverview(in OverviewInput) Overview {
	ov := Overview{
		Range:      DateRange{From: dates.Format(in.From), To: dates.Format(in.To)},
		NextTrip:   ToNextTrip(in.NextTrip),
		Monthly:    []Month{},
		Campaigns:  []CampaignRow{},
		Weather:    []WeatherRow{},
		PriceBands: []PriceBand{},
		Warnings:   []string{},
	}

	var active []domain.Trip
	for _, t := range in.Trips {
		if t.Status != domain.TripCancelled {
			active = append(active, t)
		}
	}
	ov.DataOrigin = DataOrigin(active)

	var total agg
	months := map[string]*agg{}
	var monthKeys []string
	dayTypes := map[string]*agg{dates.Weekday: {}, dates.Weekend: {}}
	type campKey struct {
		id   uuid.UUID
		none bool
	}
	camps := map[campKey]*agg{}
	campNames := map[campKey]string{}
	var campOrder []campKey
	weather := map[string]*agg{}
	bands := map[int64]*agg{}

	for _, t := range active {
		if t.Status == domain.TripScheduled && !t.TripDate.Before(in.Today) {
			ov.Upcoming.TripCount++
			ov.Upcoming.Capacity += t.Capacity
			ov.Upcoming.ReservedPassengers += t.ReservedPassengers
			ov.Upcoming.BookedAmountKurus += t.BookedAmountKurus
		}
		if t.Status != domain.TripCompleted {
			continue
		}
		total.add(t)
		if t.AttendedPassengers() == nil {
			ov.Completed.TripsMissingAttendance++
		}
		if t.Costs == nil {
			ov.Completed.TripsMissingCosts++
		}

		mk := dates.MonthKey(t.TripDate)
		if months[mk] == nil {
			months[mk] = &agg{}
			monthKeys = append(monthKeys, mk)
		}
		months[mk].add(t)
		dayTypes[t.DayType()].add(t)

		ck := campKey{none: true}
		name := "Kampanyasız"
		if t.CampaignID != nil {
			ck = campKey{id: *t.CampaignID}
			if t.CampaignName != nil {
				name = *t.CampaignName
			}
		}
		if camps[ck] == nil {
			camps[ck] = &agg{}
			campNames[ck] = name
			campOrder = append(campOrder, ck)
		}
		camps[ck].add(t)

		if t.WeatherCategory != nil {
			if weather[*t.WeatherCategory] == nil {
				weather[*t.WeatherCategory] = &agg{}
			}
			weather[*t.WeatherCategory].add(t)
		}

		band := (t.UnitPriceKurus / PriceBandWidthKurus) * PriceBandWidthKurus
		if bands[band] == nil {
			bands[band] = &agg{}
		}
		bands[band].add(t)
	}

	ov.Upcoming.ExpectedOccupancyPct = pct(float64(ov.Upcoming.ReservedPassengers), float64(ov.Upcoming.Capacity))

	ov.Completed.TripCount = total.trips
	ov.Completed.Capacity = total.capacity
	ov.Completed.AttendedPassengers = total.attendedPtr()
	ov.Completed.RealizedOccupancyPct = total.occupancy()
	ov.Completed.RevenueKurus = total.revenuePtr()
	ov.Completed.CostKurus = total.costPtr()
	ov.Completed.ProfitKurus = total.profitPtr()

	sort.Strings(monthKeys)
	for _, mk := range monthKeys {
		a := months[mk]
		ov.Monthly = append(ov.Monthly, Month{
			Month: mk, TripCount: a.trips, Capacity: a.capacity, Passengers: a.attendedPtr(),
			OccupancyPct: a.occupancy(), RevenueKurus: a.revenuePtr(), CostKurus: a.costPtr(), ProfitKurus: a.profitPtr(),
		})
	}

	for _, dt := range []string{dates.Weekday, dates.Weekend} {
		a := dayTypes[dt]
		ov.DayTypes = append(ov.DayTypes, DayTypeRow{
			DayType: dt, TripCount: a.trips, AvgOccupancyPct: a.occupancy(), AvgUnitPriceKurus: a.avgPrice(),
			RevenueKurus: a.revenuePtr(), ProfitKurus: a.profitPtr(),
		})
	}

	// Kampanyasız önce, ardından kampanyalar isme göre.
	sort.SliceStable(campOrder, func(i, j int) bool {
		if campOrder[i].none != campOrder[j].none {
			return campOrder[i].none
		}
		return campNames[campOrder[i]] < campNames[campOrder[j]]
	})
	for _, ck := range campOrder {
		a := camps[ck]
		row := CampaignRow{Name: campNames[ck], TripCount: a.trips, AvgOccupancyPct: a.occupancy(),
			AvgUnitPriceKurus: a.avgPrice(), AvgProfitKurus: a.avgProfit()}
		if !ck.none {
			id := ck.id
			row.CampaignID = &id
		}
		ov.Campaigns = append(ov.Campaigns, row)
	}

	for _, cat := range domain.WeatherOrder {
		if a := weather[cat]; a != nil {
			ov.Weather = append(ov.Weather, WeatherRow{Category: cat, TripCount: a.trips, AvgOccupancyPct: a.occupancy()})
		}
	}

	var bandKeys []int64
	for k := range bands {
		bandKeys = append(bandKeys, k)
	}
	sort.Slice(bandKeys, func(i, j int) bool { return bandKeys[i] < bandKeys[j] })
	for _, k := range bandKeys {
		a := bands[k]
		ov.PriceBands = append(ov.PriceBands, PriceBand{MinKurus: k, MaxKurus: k + PriceBandWidthKurus - 1,
			TripCount: a.trips, AvgOccupancyPct: a.occupancy(), AvgRevenueKurus: a.avgRevenue()})
	}

	if ov.DataOrigin == domain.OriginSynthetic || ov.DataOrigin == "mixed" {
		ov.Warnings = append(ov.Warnings, SyntheticWarning)
	}
	if n := ov.Completed.TripsMissingAttendance; n > 0 {
		ov.Warnings = append(ov.Warnings, fmt.Sprintf(
			"%d tamamlanmış turda katılım eksik. Dönemin doluluğu, geliri ve kârı hesaplanamadı.", n))
	}
	if n := ov.Completed.TripsMissingCosts; n > 0 {
		ov.Warnings = append(ov.Warnings, fmt.Sprintf(
			"%d tamamlanmış turda gider eksik. Dönemin toplam gideri ve kârı hesaplanamadı.", n))
	}
	if total.trips == 0 {
		ov.Warnings = append(ov.Warnings, "Seçilen aralıkta tamamlanmış tur yok.")
	} else if total.trips < minReliableTrips {
		ov.Warnings = append(ov.Warnings, "Tamamlanmış tur sayısı az; karşılaştırmalar güvenilir değil.")
	}
	return ov
}
