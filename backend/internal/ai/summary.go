// Package ai, toplulaştırılmış analiz özetini Gemini'ye gönderir; erişilemezse
// deterministik kurallı analiz üretir. Rakamların kaynağı analytics paketidir.
package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"

	"tekneturu/backend/internal/analytics"
)

const PromptVersion = "v1"

// Summary, LLM'e gönderilen anonim özet. Müşteri verisi, ham kayıt veya kimlik içermez.
// Tutarlar TL (tam sayı) olarak verilir.
type Summary struct {
	PromptVersion string              `json:"prompt_version"`
	DataOrigin    string              `json:"data_origin"`
	Range         analytics.DateRange `json:"range"`
	BoatCapacity  int                 `json:"boat_capacity"`
	Completed     CompletedSummary    `json:"completed"`
	Upcoming      UpcomingSummary     `json:"upcoming"`
	DayTypes      []DayTypeSummary    `json:"day_types"`
	Campaigns     []CampaignSummary   `json:"campaigns"`
	Weather       []WeatherSummary    `json:"weather"`
	Monthly       []MonthSummary      `json:"monthly"`
	Forecast      *ForecastSummary    `json:"forecast"`
	Warnings      []string            `json:"warnings"`
}

type CompletedSummary struct {
	TripCount              int      `json:"trip_count"`
	RealizedOccupancyPct   *float64 `json:"realized_occupancy_pct"`
	RevenueTRY             *int64   `json:"revenue_try"`
	CostTRY                *int64   `json:"cost_try"`
	ProfitTRY              *int64   `json:"profit_try"`
	TripsMissingCosts      int      `json:"trips_missing_costs"`
	TripsMissingAttendance int      `json:"trips_missing_attendance"`
}

type UpcomingSummary struct {
	TripCount            int      `json:"trip_count"`
	ExpectedOccupancyPct *float64 `json:"expected_occupancy_pct"`
	BookedTRY            int64    `json:"booked_try"`
}

type DayTypeSummary struct {
	DayType         string   `json:"day_type"`
	TripCount       int      `json:"trip_count"`
	AvgOccupancyPct *float64 `json:"avg_occupancy_pct"`
	AvgUnitPriceTRY *int64   `json:"avg_unit_price_try"`
}

type CampaignSummary struct {
	Name            string   `json:"name"`
	TripCount       int      `json:"trip_count"`
	AvgOccupancyPct *float64 `json:"avg_occupancy_pct"`
	AvgUnitPriceTRY *int64   `json:"avg_unit_price_try"`
	AvgProfitTRY    *int64   `json:"avg_profit_try"`
}

type WeatherSummary struct {
	Category        string   `json:"category"`
	TripCount       int      `json:"trip_count"`
	AvgOccupancyPct *float64 `json:"avg_occupancy_pct"`
}

type MonthSummary struct {
	Month        string   `json:"month"`
	TripCount    int      `json:"trip_count"`
	OccupancyPct *float64 `json:"occupancy_pct"`
	ProfitTRY    *int64   `json:"profit_try"`
}

type ForecastSummary struct {
	TripDate            string            `json:"trip_date"`
	DayType             string            `json:"day_type"`
	Confidence          string            `json:"confidence"`
	SampleSize          int               `json:"sample_size"`
	BandWidened         bool              `json:"band_widened"`
	CurrentUnitPriceTRY *int64            `json:"current_unit_price_try"`
	ReservedPassengers  int               `json:"reserved_passengers"`
	Capacity            int               `json:"capacity"`
	Scenarios           []ScenarioSummary `json:"scenarios"`
	BestScenarioLabel   *string           `json:"best_scenario_label"`
	Limitations         []string          `json:"limitations"`
}

type ScenarioSummary struct {
	Label                string  `json:"label"`
	UnitPriceTRY         int64   `json:"unit_price_try"`
	ExpectedPassengers   int     `json:"expected_passengers"`
	ExpectedOccupancyPct float64 `json:"expected_occupancy_pct"`
	ExpectedRevenueTRY   int64   `json:"expected_revenue_try"`
	ExpectedProfitTRY    *int64  `json:"expected_profit_try"`
	SampleSize           int     `json:"sample_size"`
	IsCurrent            bool    `json:"is_current"`
}

func tl(k int64) int64 { return int64(math.Round(float64(k) / 100)) }

func tlPtr(k *int64) *int64 {
	if k == nil {
		return nil
	}
	v := tl(*k)
	return &v
}

const maxMonths = 12

// BuildSummary, overview ve (varsa) forecast sonuçlarından LLM özetini üretir.
func BuildSummary(ov analytics.Overview, fc *analytics.Forecast, boatCapacity int) Summary {
	s := Summary{
		PromptVersion: PromptVersion,
		DataOrigin:    ov.DataOrigin,
		Range:         ov.Range,
		BoatCapacity:  boatCapacity,
		Completed: CompletedSummary{
			TripCount:              ov.Completed.TripCount,
			RealizedOccupancyPct:   ov.Completed.RealizedOccupancyPct,
			RevenueTRY:             tlPtr(ov.Completed.RevenueKurus),
			CostTRY:                tlPtr(ov.Completed.CostKurus),
			ProfitTRY:              tlPtr(ov.Completed.ProfitKurus),
			TripsMissingCosts:      ov.Completed.TripsMissingCosts,
			TripsMissingAttendance: ov.Completed.TripsMissingAttendance,
		},
		Upcoming: UpcomingSummary{
			TripCount:            ov.Upcoming.TripCount,
			ExpectedOccupancyPct: ov.Upcoming.ExpectedOccupancyPct,
			BookedTRY:            tl(ov.Upcoming.BookedAmountKurus),
		},
		DayTypes:  []DayTypeSummary{},
		Campaigns: []CampaignSummary{},
		Weather:   []WeatherSummary{},
		Monthly:   []MonthSummary{},
		Warnings:  append([]string{}, ov.Warnings...),
	}
	for _, d := range ov.DayTypes {
		s.DayTypes = append(s.DayTypes, DayTypeSummary{DayType: d.DayType, TripCount: d.TripCount,
			AvgOccupancyPct: d.AvgOccupancyPct, AvgUnitPriceTRY: tlPtr(d.AvgUnitPriceKurus)})
	}
	for _, c := range ov.Campaigns {
		s.Campaigns = append(s.Campaigns, CampaignSummary{Name: c.Name, TripCount: c.TripCount,
			AvgOccupancyPct: c.AvgOccupancyPct, AvgUnitPriceTRY: tlPtr(c.AvgUnitPriceKurus), AvgProfitTRY: tlPtr(c.AvgProfitKurus)})
	}
	for _, w := range ov.Weather {
		s.Weather = append(s.Weather, WeatherSummary{Category: w.Category, TripCount: w.TripCount, AvgOccupancyPct: w.AvgOccupancyPct})
	}
	months := ov.Monthly
	if len(months) > maxMonths {
		months = months[len(months)-maxMonths:]
	}
	for _, m := range months {
		s.Monthly = append(s.Monthly, MonthSummary{Month: m.Month, TripCount: m.TripCount,
			OccupancyPct: m.OccupancyPct, ProfitTRY: tlPtr(m.ProfitKurus)})
	}
	if fc != nil {
		fs := &ForecastSummary{
			TripDate: fc.TripDate, DayType: fc.DayType, Confidence: fc.Confidence, SampleSize: fc.SampleSize,
			BandWidened: fc.BandWidened, CurrentUnitPriceTRY: tlPtr(fc.CurrentUnitPriceKurus),
			ReservedPassengers: fc.ReservedPassengers, Capacity: fc.Capacity,
			Scenarios: []ScenarioSummary{}, BestScenarioLabel: fc.BestScenarioLabel,
			Limitations: append([]string{}, fc.Limitations...),
		}
		for _, sc := range fc.Scenarios {
			fs.Scenarios = append(fs.Scenarios, ScenarioSummary{
				Label: sc.Label, UnitPriceTRY: tl(sc.UnitPriceKurus), ExpectedPassengers: sc.ExpectedPassengers,
				ExpectedOccupancyPct: sc.ExpectedOccupancyPct, ExpectedRevenueTRY: tl(sc.ExpectedRevenueKurus),
				ExpectedProfitTRY: tlPtr(sc.ExpectedProfitKurus), SampleSize: sc.SampleSize, IsCurrent: sc.IsCurrent,
			})
		}
		s.Forecast = fs
	}
	return s
}

// Hash, özet + model için önbellek anahtarı üretir. Veri değişince hash değişir.
func Hash(s Summary, model string) string {
	b, _ := json.Marshal(s)
	h := sha256.New()
	h.Write([]byte(PromptVersion + "|" + model + "|"))
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}
