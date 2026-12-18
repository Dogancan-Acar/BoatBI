package analytics

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
	"tekneturu/backend/internal/importer"
)

// Gömülü sentetik veri setlerinde sezon etkisi fiyat etkisinden ayrılabilmeli: veri genelinde
// fiyat ile doluluk birlikte artsa da (yüksek sezon) sezon içinde ilişki negatiftir.
func TestForecastOnSyntheticDataset(t *testing.T) {
	t.Run("Prenses Miraç", func(t *testing.T) {
		checkDatasetForecast(t, "../seed/data/bootiq_sentetik_2025_2026.csv",
			domain.Boat{ID: uuid.New(), Name: "Prenses Miraç", Capacity: 24}, [3]int64{105000, 135000, 145000})
	})
	t.Run("Deniz Yıldızı", func(t *testing.T) {
		checkDatasetForecast(t, "../seed/data/kaya_denizcilik_sentetik_2025_2026.csv",
			domain.Boat{ID: uuid.New(), Name: "Deniz Yıldızı", Capacity: 18}, [3]int64{100000, 130000, 140000})
	})
}

// prices: düşük sezon hafta içi, yüksek sezon hafta içi, yüksek sezon hafta sonu (kuruş).
func checkDatasetForecast(t *testing.T, path string, boat domain.Boat, prices [3]int64) {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := importer.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	var history []domain.Trip
	for _, r := range rows {
		c := r.Costs
		history = append(history, makeCompletedTrip(boat.ID, r.Date, r.Capacity, r.PriceKurus, r.Sold,
			&domain.Costs{FuelKurus: c.Fuel, FoodKurus: c.Food, StaffKurus: c.Staff, OtherKurus: c.Other},
			domain.OriginSynthetic))
	}

	cases := []struct {
		name   string
		target time.Time
		price  int64
	}{
		{"düşük sezon hafta içi", dates.Date(2026, time.December, 22), prices[0]},
		{"yüksek sezon hafta içi", dates.Date(2027, time.July, 13), prices[1]},
		{"yüksek sezon hafta sonu", dates.Date(2027, time.July, 17), prices[2]},
	}
	for _, tc := range cases {
		fc := BuildForecast(ForecastInput{Boat: boat, TargetDate: tc.target, FallbackPriceKurus: tc.price, History: history})
		if fc.Confidence == "insufficient" || fc.BandWidened {
			t.Fatalf("%s: sezon eşleşmesiyle yeterli örnek bulunmalı (güven=%s, genişletildi=%v, n=%d)",
				tc.name, fc.Confidence, fc.BandWidened, fc.SampleSize)
		}
		low, high := fc.Scenarios[0], fc.Scenarios[4]
		if low.ExpectedPassengers <= high.ExpectedPassengers {
			t.Errorf("%s: sezon içinde fiyat düşünce beklenen yolcu artmalı (-%%20: %d, +%%20: %d)",
				tc.name, low.ExpectedPassengers, high.ExpectedPassengers)
		}
		t.Logf("%s: n=%d güven=%s en iyi=%s | -%%20 %d kişi kâr %d | mevcut %d kişi kâr %d | +%%20 %d kişi kâr %d",
			tc.name, fc.SampleSize, fc.Confidence, *fc.BestScenarioLabel,
			low.ExpectedPassengers, *low.ExpectedProfitKurus/100,
			fc.Scenarios[2].ExpectedPassengers, *fc.Scenarios[2].ExpectedProfitKurus/100,
			high.ExpectedPassengers, *high.ExpectedProfitKurus/100)
	}
}
