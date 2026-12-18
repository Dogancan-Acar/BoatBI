package analytics

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
)

func makeCompletedTrip(boatID uuid.UUID, d time.Time, cap int, price int64, attended int, costs *domain.Costs, origin string) domain.Trip {
	return domain.Trip{
		ID:                   uuid.New(),
		BoatID:               boatID,
		BoatName:             "Prenses Miraç",
		TripDate:             d,
		Status:               domain.TripCompleted,
		Capacity:             cap,
		UnitPriceKurus:       price,
		DataOrigin:           origin,
		Costs:                costs,
		ReservedPassengers:   attended,
		BookedAmountKurus:    int64(attended) * price,
		ActiveReservations:   1,
		AttendanceKnownCount: 1,
		AttendedSum:          attended,
		AttendedRevenueKurus: int64(attended) * price,
	}
}

func TestBuildForecastScenariosAndBounds(t *testing.T) {
	boatID := uuid.New()
	boat := domain.Boat{ID: boatID, Name: "Prenses Miraç", Capacity: 50}
	target := dates.Date(2026, time.July, 15) // Çarşamba (weekday)

	// 12 hafta içi tamamlanmış tur: fiyat düştükçe doluluk artıyor.
	prices := []int64{120000, 125000, 130000, 135000, 140000, 145000, 150000, 155000, 160000, 165000, 170000, 175000}
	attended := []int{44, 42, 40, 38, 35, 33, 30, 28, 25, 23, 21, 19}
	var history []domain.Trip
	d := dates.Date(2026, time.June, 1)
	for i := range prices {
		for dates.DayType(d) != dates.Weekday {
			d = dates.AddDays(d, 1)
		}
		costs := &domain.Costs{
			FuelKurus:  900000,
			FoodKurus:  int64(attended[i]) * 20000,
			StaffKurus: 800000,
			OtherKurus: 100000,
		}
		history = append(history, makeCompletedTrip(boatID, d, 50, prices[i], attended[i], costs, domain.OriginSynthetic))
		d = dates.AddDays(d, 1)
	}

	scheduled := domain.Trip{
		ID:                 uuid.New(),
		BoatID:             boatID,
		BoatName:           boat.Name,
		TripDate:           target,
		Status:             domain.TripScheduled,
		Capacity:           50,
		UnitPriceKurus:     150000,
		ReservedPassengers: 22,
		BookedAmountKurus:  22 * 150000,
	}

	fc := BuildForecast(ForecastInput{
		Boat:       boat,
		TargetDate: target,
		Trip:       &scheduled,
		History:    history,
	})

	if fc.Confidence != "medium" || fc.BandWidened || fc.SampleSize != 12 {
		t.Fatalf("beklenmeyen güven/örnek: confidence=%s widened=%v n=%d", fc.Confidence, fc.BandWidened, fc.SampleSize)
	}
	if len(fc.Scenarios) != 5 {
		t.Fatalf("5 senaryo beklendi, gelen: %d", len(fc.Scenarios))
	}
	wantLabels := []string{"-%20", "-%10", "Mevcut", "+%10", "+%20"}
	for i, sc := range fc.Scenarios {
		if sc.Label != wantLabels[i] {
			t.Errorf("senaryo[%d] etiketi = %q, beklenen %q", i, sc.Label, wantLabels[i])
		}
		if sc.ExpectedPassengers < scheduled.ReservedPassengers || sc.ExpectedPassengers > boat.Capacity {
			t.Errorf("senaryo %s yolcu sınır dışı: %d (min=%d max=%d)", sc.Label, sc.ExpectedPassengers, scheduled.ReservedPassengers, boat.Capacity)
		}
		if sc.ExpectedPassengersP25 == nil || sc.ExpectedPassengersP75 == nil {
			t.Errorf("senaryo %s P25/P75 bekleniyor (n=%d)", sc.Label, fc.SampleSize)
		}
		if sc.ExpectedCostKurus == nil || sc.ExpectedProfitKurus == nil {
			t.Errorf("senaryo %s gider/kâr hesaplanmalı", sc.Label)
		} else if *sc.ExpectedProfitKurus != sc.ExpectedRevenueKurus-*sc.ExpectedCostKurus {
			t.Errorf("senaryo %s kâr tutarsız: %d != %d - %d", sc.Label, *sc.ExpectedProfitKurus, sc.ExpectedRevenueKurus, *sc.ExpectedCostKurus)
		}
	}
	// Mevcut rezervasyonlar kendi fiyatında korunmalı (+%20 senaryosunda yeni yolcu yoksa gelir = reservedAmount).
	if fc.Scenarios[0].ExpectedPassengers <= fc.Scenarios[4].ExpectedPassengers {
		t.Errorf("negatif fiyat elastikiyetinde -%%20 senaryosu +%%20'den fazla yolcu beklemeli: %d <= %d",
			fc.Scenarios[0].ExpectedPassengers, fc.Scenarios[4].ExpectedPassengers)
	}
	if fc.BestScenarioLabel == nil {
		t.Fatal("en iyi senaryo etiketi boş")
	}
}

func TestBuildForecastInsufficientAndWidened(t *testing.T) {
	boatID := uuid.New()
	boat := domain.Boat{ID: boatID, Name: "Mavi Yolcu", Capacity: 30}
	target := dates.Date(2026, time.December, 20) // Pazar (weekend)

	t.Run("insufficient samples", func(t *testing.T) {
		var history []domain.Trip
		for i := 0; i < 4; i++ {
			history = append(history, makeCompletedTrip(boatID, dates.Date(2026, time.July, 1+i), 30, 130000, 20, nil, domain.OriginReal))
		}
		fc := BuildForecast(ForecastInput{
			Boat:               boat,
			TargetDate:         target,
			FallbackPriceKurus: 130000,
			History:            history,
		})
		if fc.Confidence != "insufficient" || len(fc.Scenarios) != 0 || fc.BestScenarioLabel != nil {
			t.Fatalf("yetersiz veride öneri üretilmemeli: %+v", fc)
		}
	})

	t.Run("band widened to season-agnostic weekend", func(t *testing.T) {
		var history []domain.Trip
		d := dates.Date(2026, time.July, 4) // Cumartesi
		for i := 0; i < 6; i++ {
			history = append(history, makeCompletedTrip(boatID, d, 30, 130000+int64(i)*5000, 24-i, nil, domain.OriginReal))
			d = dates.AddDays(d, 7)
		}
		fc := BuildForecast(ForecastInput{
			Boat:               boat,
			TargetDate:         target,
			FallbackPriceKurus: 140000,
			History:            history,
		})
		if !fc.BandWidened || fc.Confidence != "low" || len(fc.Scenarios) != 5 {
			t.Fatalf("bant genişletme bekleniyor: widened=%v conf=%s scenarios=%d", fc.BandWidened, fc.Confidence, len(fc.Scenarios))
		}
		// Gider kaydı olmadığından kâr nil olmalı (0 kabul edilmez).
		for _, sc := range fc.Scenarios {
			if sc.ExpectedCostKurus != nil || sc.ExpectedProfitKurus != nil {
				t.Errorf("gider yokken kâr/gider nil olmalı: %+v", sc)
			}
		}
	})
}

func TestBuildForecastReservedFloorNoteAndRefPrice(t *testing.T) {
	boatID := uuid.New()
	boat := domain.Boat{ID: boatID, Name: "Prenses Miraç", Capacity: 24}
	target := dates.Date(2026, time.December, 18)

	// Düşük sezon hafta içi geçmişi: 1000 TL medyan, ortalama ~8 kişi (6..11).
	prices := []int64{85000, 90000, 95000, 100000, 105000, 110000, 115000, 120000}
	attended := []int{11, 10, 9, 8, 8, 7, 6, 6}
	var history []domain.Trip
	d := dates.Date(2026, time.March, 2)
	for i := range prices {
		for dates.DayType(d) != dates.Weekday {
			d = dates.AddDays(d, 1)
		}
		history = append(history, makeCompletedTrip(boatID, d, 24, prices[i], attended[i], nil, domain.OriginSynthetic))
		d = dates.AddDays(d, 1)
	}

	// Tur şimdiden 14 rezervasyona ulaşmışsa tüm senaryolar 14'e sabitlenir ve açıklama notu düşülür.
	overbooked := domain.Trip{
		ID: uuid.New(), BoatID: boatID, BoatName: boat.Name, TripDate: target,
		Status: domain.TripScheduled, Capacity: 24, UnitPriceKurus: 90000,
		ReservedPassengers: 14, BookedAmountKurus: 14 * 90000,
	}
	fc := BuildForecast(ForecastInput{Boat: boat, TargetDate: target, Trip: &overbooked, History: history})
	found := false
	for _, lim := range fc.Limitations {
		if len(lim) > 20 && lim[:29] == "Bu turdaki mevcut rezervasyon" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("tüm senaryolar mevcut rezervasyona sabitlendiğinde açıklama notu bekleniyor: %+v", fc.Limitations)
	}
	// İndirimli 900 TL fiyat medyan 1025 TL'ye oranlandığı için Mevcut (900 TL) daha yüksek talep (rel < 1) beklemeli.
	openTrip := overbooked
	openTrip.ReservedPassengers = 2
	openTrip.BookedAmountKurus = 2 * 90000
	fcOpen := BuildForecast(ForecastInput{Boat: boat, TargetDate: target, Trip: &openTrip, History: history})
	if fcOpen.Scenarios[0].ExpectedPassengers <= fcOpen.Scenarios[4].ExpectedPassengers {
		t.Fatalf("açık kapasitede -%%20 senaryosu +%%20'den fazla yolcu beklemeli: %d <= %d",
			fcOpen.Scenarios[0].ExpectedPassengers, fcOpen.Scenarios[4].ExpectedPassengers)
	}
}
