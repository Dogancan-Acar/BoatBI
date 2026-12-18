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

// Benzer gün yaklaşımı: tamamlanmış benzer turlarda gözlenen doluluk ile göreli fiyat
// (aynı yıl ve gün tipindeki medyan fiyata oran) arasındaki doğrusal ilişki kullanılır.

type Scenario struct {
	Label                 string  `json:"label"`
	PriceChangePct        int     `json:"price_change_pct"`
	UnitPriceKurus        int64   `json:"unit_price_kurus"`
	ExpectedPassengers    int     `json:"expected_passengers"`
	ExpectedPassengersP25 *int    `json:"expected_passengers_p25"`
	ExpectedPassengersP75 *int    `json:"expected_passengers_p75"`
	ExpectedOccupancyPct  float64 `json:"expected_occupancy_pct"`
	ExpectedRevenueKurus  int64   `json:"expected_revenue_kurus"`
	ExpectedCostKurus     *int64  `json:"expected_cost_kurus"`
	ExpectedProfitKurus   *int64  `json:"expected_profit_kurus"`
	SampleSize            int     `json:"sample_size"`
	IsCurrent             bool    `json:"is_current"`
}

type Forecast struct {
	BoatID                uuid.UUID  `json:"boat_id"`
	BoatName              string     `json:"boat_name"`
	TripDate              string     `json:"trip_date"`
	DayType               string     `json:"day_type"`
	Capacity              int        `json:"capacity"`
	CurrentUnitPriceKurus *int64     `json:"current_unit_price_kurus"`
	ReservedPassengers    int        `json:"reserved_passengers"`
	Confidence            string     `json:"confidence"`
	SampleSize            int        `json:"sample_size"`
	BandWidened           bool       `json:"band_widened"`
	MatchingCriteria      []string   `json:"matching_criteria"`
	Scenarios             []Scenario `json:"scenarios"`
	BestScenarioLabel     *string    `json:"best_scenario_label"`
	Assumptions           []string   `json:"assumptions"`
	Limitations           []string   `json:"limitations"`
}

type ForecastInput struct {
	Boat       domain.Boat
	TargetDate time.Time
	// Trip, hedef tarihteki mevcut tur (yoksa nil).
	Trip *domain.Trip
	// FallbackPriceKurus, tur yoksa kullanılacak son benzer tur fiyatı (0 = bilinmiyor).
	FallbackPriceKurus int64
	// History, teknenin geçmiş turları; yalnız tamamlanmış ve katılımı tam olanlar kullanılır.
	History []domain.Trip
}

const (
	MinForecastSamples    = 5
	scenarioBandTolerance = 0.05
	minResidualSamples    = 8
)

var scenarioSteps = []int{-20, -10, 0, 10, 20}

func ScenarioLabel(pctChange int) string {
	switch {
	case pctChange == 0:
		return "Mevcut"
	case pctChange < 0:
		return fmt.Sprintf("-%%%d", -pctChange)
	default:
		return fmt.Sprintf("+%%%d", pctChange)
	}
}

func DayTypeLabel(dt string) string {
	if dt == dates.Weekend {
		return "Hafta sonu"
	}
	return "Hafta içi"
}

type sample struct {
	trip     domain.Trip
	occ      float64 // katılan / kapasite (0..1)
	relPrice float64 // fiyat / referans medyan fiyat
}

func median(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// quantile, doğrusal enterpolasyonla q (0..1) yüzdeliğini döndürür.
func quantile(vals []float64, q float64) float64 {
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	if len(s) == 0 {
		return 0
	}
	pos := q * float64(len(s)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return s[lo]
	}
	return s[lo] + (s[hi]-s[lo])*(pos-float64(lo))
}

// buildSamples, tamamlanmış ve katılımı tam turları referans fiyata göre normalize eder.
// Referans, aynı yıl, sezon ve gün tipindeki medyan fiyattır; böylece sezonun hem fiyatı hem
// talebi birlikte yükseltmesi fiyat etkisi sanılmaz.
func buildSamples(history []domain.Trip, before time.Time) []sample {
	type refKey struct {
		year   int
		season string
		dt     string
	}
	prices := map[refKey][]float64{}
	var usable []domain.Trip
	for _, t := range history {
		if t.Status != domain.TripCompleted || t.AttendedPassengers() == nil || !t.TripDate.Before(before) || t.Capacity <= 0 {
			continue
		}
		usable = append(usable, t)
		k := refKey{t.TripDate.Year(), dates.Season(t.TripDate), t.DayType()}
		prices[k] = append(prices[k], float64(t.UnitPriceKurus))
	}
	out := make([]sample, 0, len(usable))
	for _, t := range usable {
		ref := median(prices[refKey{t.TripDate.Year(), dates.Season(t.TripDate), t.DayType()}])
		if ref <= 0 {
			continue
		}
		out = append(out, sample{
			trip:     t,
			occ:      float64(*t.AttendedPassengers()) / float64(t.Capacity),
			relPrice: float64(t.UnitPriceKurus) / ref,
		})
	}
	return out
}

func BuildForecast(in ForecastInput) Forecast {
	dt := dates.DayType(in.TargetDate)
	f := Forecast{
		BoatID:           in.Boat.ID,
		BoatName:         in.Boat.Name,
		TripDate:         dates.Format(in.TargetDate),
		DayType:          dt,
		Capacity:         in.Boat.Capacity,
		Scenarios:        []Scenario{},
		MatchingCriteria: []string{},
		Assumptions:      []string{},
		Limitations:      []string{"Korelasyon nedensellik değildir; öneriler karar desteğidir.", "Hava durumu tahmini hesaba katılmadı."},
	}

	var currentPrice int64
	var reservedAmount int64
	if in.Trip != nil {
		f.Capacity = in.Trip.Capacity
		currentPrice = in.Trip.UnitPriceKurus
		f.ReservedPassengers = in.Trip.ReservedPassengers
		reservedAmount = in.Trip.BookedAmountKurus
		if in.Trip.Status == domain.TripCancelled {
			f.Limitations = append(f.Limitations, "Bu tarihteki tur iptal edilmiş.")
			f.ReservedPassengers = 0
			reservedAmount = 0
		}
	} else if in.FallbackPriceKurus > 0 {
		currentPrice = in.FallbackPriceKurus
		f.Assumptions = append(f.Assumptions,
			"Bu tarih için henüz tur oluşturulmamış; mevcut fiyat olarak son benzer turun fiyatı kullanıldı.")
	}
	if currentPrice > 0 {
		p := currentPrice
		f.CurrentUnitPriceKurus = &p
	}

	all := buildSamples(in.History, in.TargetDate)
	synthetic := false
	for _, s := range all {
		if s.trip.DataOrigin == domain.OriginSynthetic {
			synthetic = true
			break
		}
	}
	if synthetic {
		f.Limitations = append(f.Limitations, SyntheticWarning)
	}

	// Eşleştirme seviyeleri: dar → geniş.
	levels := []struct {
		criteria []string
		match    func(sample) bool
	}{
		{[]string{"Aynı tekne", DayTypeLabel(dt), dates.SeasonLabel(dates.Season(in.TargetDate))}, func(s sample) bool {
			return s.trip.DayType() == dt && dates.Season(s.trip.TripDate) == dates.Season(in.TargetDate)
		}},
		{[]string{"Aynı tekne", DayTypeLabel(dt)}, func(s sample) bool { return s.trip.DayType() == dt }},
		{[]string{"Aynı tekne"}, func(s sample) bool { return true }},
	}
	var matched []sample
	for i, lvl := range levels {
		var m []sample
		for _, s := range all {
			if lvl.match(s) {
				m = append(m, s)
			}
		}
		matched = m
		f.MatchingCriteria = lvl.criteria
		f.BandWidened = i > 0
		if len(m) >= MinForecastSamples {
			break
		}
	}
	f.SampleSize = len(matched)
	if f.BandWidened {
		f.Limitations = append(f.Limitations,
			"Yeterli benzer gün bulunamadığı için eşleştirme kriterleri genişletildi; tahminin güvenilirliği daha düşüktür.")
	}

	if len(matched) < MinForecastSamples || currentPrice <= 0 || f.Capacity <= 0 {
		f.Confidence = "insufficient"
		if currentPrice <= 0 {
			f.Limitations = append(f.Limitations, "Bu tekne için fiyat bilgisi bulunamadı.")
		}
		f.Limitations = append(f.Limitations, fmt.Sprintf(
			"Tahmin için en az %d benzer tamamlanmış tur gerekir; bulunan: %d. Öneri üretilmedi.",
			MinForecastSamples, len(matched)))
		return f
	}

	f.Confidence = confidence(len(matched), f.BandWidened)

	// Doğrusal model: doluluk = a + b × göreli fiyat.
	xs := make([]float64, len(matched))
	ys := make([]float64, len(matched))
	for i, s := range matched {
		xs[i], ys[i] = s.relPrice, s.occ
	}
	a, b, slopeNote := fitLine(xs, ys)
	f.Assumptions = append(f.Assumptions,
		"Benzer geçmiş turlarda gözlenen doluluk ile göreli fiyat (aynı yıl, sezon ve gün tipindeki medyan fiyata oran) arasındaki doğrusal ilişki kullanıldı.")
	if slopeNote != "" {
		f.Assumptions = append(f.Assumptions, slopeNote)
	}
	var resid []float64
	if len(matched) >= minResidualSamples {
		for i := range xs {
			resid = append(resid, ys[i]-(a+b*xs[i]))
		}
		f.Assumptions = append(f.Assumptions, "P25–P75 aralığı benzer turlardaki sapmaların çeyrekliklerinden hesaplandı.")
	}

	// Gider modeli: sabit gider medyanı + yolcu başı yemek gideri medyanı.
	var fixed, foodPP []float64
	for _, s := range matched {
		if s.trip.Costs == nil {
			continue
		}
		fixed = append(fixed, float64(s.trip.Costs.FixedTotal()))
		if att := *s.trip.AttendedPassengers(); att > 0 {
			foodPP = append(foodPP, float64(s.trip.Costs.FoodKurus)/float64(att))
		}
	}
	hasCost := len(fixed) > 0
	fixedCost, foodPerPax := median(fixed), median(foodPP)
	if hasCost {
		f.Assumptions = append(f.Assumptions, fmt.Sprintf(
			"Sabit gider (yakıt, personel, diğer) benzer %d turun medyanı, yemek gideri yolcu başı medyan olarak alındı.", len(fixed)))
	} else {
		f.Limitations = append(f.Limitations, "Benzer turlarda gider kaydı yok; kâr hesaplanamadı.")
	}
	f.Assumptions = append(f.Assumptions,
		"Mevcut rezervasyonlar kayıtlı fiyatlarıyla korunur; senaryo fiyatı yalnız yeni yolculara uygulanır.",
		"Beklenen yolcu kapasiteyi aşamaz ve mevcut rezervasyon sayısının altına düşmez.")

	minRel, maxRel := xs[0], xs[0]
	for _, x := range xs {
		minRel, maxRel = math.Min(minRel, x), math.Max(maxRel, x)
	}

	// Senaryo fiyatlarını, matched içindeki en güncel yılın medyan fiyatına oranla ki
	// hâlihazırda kampanyalı/indirimli bir tur fiyatı medyan (1.0) sanılmasın.
	latestYear := 0
	var latestPrices []float64
	for _, s := range matched {
		y := s.trip.TripDate.Year()
		if y > latestYear {
			latestYear = y
			latestPrices = nil
		}
		if y == latestYear {
			latestPrices = append(latestPrices, float64(s.trip.UnitPriceKurus))
		}
	}
	refPrice := median(latestPrices)
	if refPrice <= 0 {
		refPrice = float64(currentPrice)
	}

	capF := float64(f.Capacity)
	rawPax := func(occ float64) int {
		occ = math.Max(0, math.Min(1, occ))
		n := int(math.Round(occ * capF))
		if n > f.Capacity {
			n = f.Capacity
		}
		return n
	}
	toPax := func(occ float64) int {
		n := rawPax(occ)
		if n < f.ReservedPassengers {
			n = f.ReservedPassengers
		}
		return n
	}

	bestIdx := -1
	allClamped := f.ReservedPassengers > 0
	rawMin, rawMax := f.Capacity, 0
	for _, step := range scenarioSteps {
		stepFactor := 1 + float64(step)/100
		price := int64(math.Round(float64(currentPrice)*stepFactor/100)) * 100 // 1 TL'ye yuvarla
		ratio := float64(price) / refPrice
		occ := a + b*ratio
		raw := rawPax(occ)
		if raw < rawMin {
			rawMin = raw
		}
		if raw > rawMax {
			rawMax = raw
		}
		if raw > f.ReservedPassengers {
			allClamped = false
		}
		sc := Scenario{
			Label:              ScenarioLabel(step),
			PriceChangePct:     step,
			UnitPriceKurus:     price,
			ExpectedPassengers: toPax(occ),
			IsCurrent:          step == 0,
		}
		if resid != nil {
			p25, p75 := toPax(occ+quantile(resid, 0.25)), toPax(occ+quantile(resid, 0.75))
			if p25 > sc.ExpectedPassengers {
				p25 = sc.ExpectedPassengers
			}
			if p75 < sc.ExpectedPassengers {
				p75 = sc.ExpectedPassengers
			}
			sc.ExpectedPassengersP25, sc.ExpectedPassengersP75 = &p25, &p75
		}
		for _, x := range xs {
			if math.Abs(x-ratio) <= scenarioBandTolerance {
				sc.SampleSize++
			}
		}
		sc.ExpectedOccupancyPct = Round1(float64(sc.ExpectedPassengers) / capF * 100)
		newPax := sc.ExpectedPassengers - f.ReservedPassengers
		sc.ExpectedRevenueKurus = reservedAmount + int64(newPax)*price
		if hasCost {
			cost := int64(math.Round(fixedCost + foodPerPax*float64(sc.ExpectedPassengers)))
			profit := sc.ExpectedRevenueKurus - cost
			sc.ExpectedCostKurus, sc.ExpectedProfitKurus = &cost, &profit
		}
		if ratio < minRel-0.02 || ratio > maxRel+0.02 {
			f.Limitations = append(f.Limitations, fmt.Sprintf(
				"%s senaryosu gözlenen fiyat aralığının dışında; sonuç doğrusal ekstrapolasyondur.", sc.Label))
		}
		f.Scenarios = append(f.Scenarios, sc)
		if bestIdx < 0 || better(sc, f.Scenarios[bestIdx]) {
			bestIdx = len(f.Scenarios) - 1
		}
	}
	if allClamped {
		f.Limitations = append(f.Limitations, fmt.Sprintf(
			"Bu turdaki mevcut rezervasyon (%d kişi), benzer geçmiş günlerin beklenen toplam talebini (%d–%d kişi) şimdiden aşıyor; senaryolar ek yolcu artışı öngörmediği için tüm satırlar mevcut rezervasyonla aynı sonuç veriyor.",
			f.ReservedPassengers, rawMin, rawMax))
	}
	if bestIdx >= 0 {
		l := f.Scenarios[bestIdx].Label
		f.BestScenarioLabel = &l
	}
	f.Limitations = append(f.Limitations, "Fiyat önerisi karar desteğidir; fiyat otomatik değiştirilmez.")
	return f
}

// better, kâr (yoksa gelir) bazında karşılaştırır; eşitlikte mevcut fiyata yakın olan seçilir.
func better(a, b Scenario) bool {
	av, bv := a.ExpectedRevenueKurus, b.ExpectedRevenueKurus
	if a.ExpectedProfitKurus != nil && b.ExpectedProfitKurus != nil {
		av, bv = *a.ExpectedProfitKurus, *b.ExpectedProfitKurus
	}
	if av != bv {
		return av > bv
	}
	return abs(a.PriceChangePct) < abs(b.PriceChangePct)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func confidence(n int, widened bool) string {
	levels := []string{"low", "medium", "high"}
	idx := 0
	switch {
	case n >= 20:
		idx = 2
	case n >= 10:
		idx = 1
	}
	if widened && idx > 0 {
		idx--
	}
	return levels[idx]
}

// fitLine, en küçük kareler doğrusu. Pozitif eğim (fiyat artınca talep artışı) karar
// desteğinde yanıltıcı olacağından eğim 0 kabul edilir ve not düşülür.
func fitLine(xs, ys []float64) (a, b float64, note string) {
	n := float64(len(xs))
	var mx, my float64
	for i := range xs {
		mx += xs[i]
		my += ys[i]
	}
	mx /= n
	my /= n
	var sxx, sxy float64
	for i := range xs {
		sxx += (xs[i] - mx) * (xs[i] - mx)
		sxy += (xs[i] - mx) * (ys[i] - my)
	}
	if sxx < 1e-9 {
		return my, 0, "Benzer turlarda fiyat çeşitliliği yok; tüm senaryolarda aynı doluluk varsayıldı."
	}
	b = sxy / sxx
	if b > 0 {
		return my, 0, "Benzer turlarda fiyat ile doluluk arasında negatif ilişki gözlenmedi; talep fiyattan bağımsız varsayıldı."
	}
	return my - b*mx, b, ""
}
