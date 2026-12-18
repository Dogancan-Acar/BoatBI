package ai

import (
	"fmt"
	"strconv"
	"strings"
)

// FormatTL, tam TL tutarını Türkçe binlik ayırıcıyla yazar: 1500000 → "1.500.000 TL".
func FormatTL(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatInt(v, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String() + " TL"
	if neg {
		return "-" + out
	}
	return out
}

func formatPct(v float64) string {
	return "%" + strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1)
}

var weatherNames = map[string]string{
	"sunny": "güneşli", "partly_cloudy": "parçalı bulutlu", "cloudy": "bulutlu", "windy": "rüzgârlı", "rainy": "yağmurlu",
}

var confidenceNames = map[string]string{
	"high": "yüksek", "medium": "orta", "low": "düşük", "insufficient": "yetersiz",
}

// RulesReport, LLM olmadan aynı özetten deterministik yorum üretir. Yeni sayı üretmez;
// yalnız özetteki değerleri karşılaştırır.
func RulesReport(s Summary) Report {
	r := Report{Findings: []string{}, Recommendations: []Recommendation{}}

	var ov []string
	c := s.Completed
	if c.TripCount > 0 && c.RealizedOccupancyPct != nil {
		ov = append(ov, fmt.Sprintf("Seçilen dönemde %d tamamlanmış turda gerçekleşen doluluk %s.", c.TripCount, formatPct(*c.RealizedOccupancyPct)))
		if c.ProfitTRY != nil {
			ov = append(ov, fmt.Sprintf("Gider kaydı olan turlarda net kâr %s.", FormatTL(*c.ProfitTRY)))
		}
	} else {
		ov = append(ov, "Seçilen dönemde katılımı girilmiş tamamlanmış tur yok.")
	}
	if s.Upcoming.TripCount > 0 && s.Upcoming.ExpectedOccupancyPct != nil {
		ov = append(ov, fmt.Sprintf("Yaklaşan %d turda rezervasyona dayalı beklenen doluluk %s.", s.Upcoming.TripCount, formatPct(*s.Upcoming.ExpectedOccupancyPct)))
	}
	r.Overview = strings.Join(ov, " ")

	// Hafta içi / hafta sonu.
	var wd, we *DayTypeSummary
	for i := range s.DayTypes {
		switch s.DayTypes[i].DayType {
		case "weekday":
			wd = &s.DayTypes[i]
		case "weekend":
			we = &s.DayTypes[i]
		}
	}
	gap := 0.0
	if wd != nil && we != nil && wd.AvgOccupancyPct != nil && we.AvgOccupancyPct != nil {
		gap = *we.AvgOccupancyPct - *wd.AvgOccupancyPct
		r.Findings = append(r.Findings, fmt.Sprintf("Hafta içi doluluk %s (%d tur), hafta sonu %s (%d tur).",
			formatPct(*wd.AvgOccupancyPct), wd.TripCount, formatPct(*we.AvgOccupancyPct), we.TripCount))
	}

	// Kampanyalar: kampanyasız turlarla karşılaştır.
	var none *CampaignSummary
	for i := range s.Campaigns {
		if s.Campaigns[i].Name == "Kampanyasız" {
			none = &s.Campaigns[i]
		}
	}
	for _, cs := range s.Campaigns {
		if cs.Name == "Kampanyasız" || cs.AvgOccupancyPct == nil || none == nil || none.AvgOccupancyPct == nil {
			continue
		}
		line := fmt.Sprintf("%q kampanyalı turlarda doluluk %s (%d tur); kampanyasız turlarda %s.",
			cs.Name, formatPct(*cs.AvgOccupancyPct), cs.TripCount, formatPct(*none.AvgOccupancyPct))
		if cs.AvgProfitTRY != nil && none.AvgProfitTRY != nil {
			line += fmt.Sprintf(" Tur başı ortalama kâr %s / %s.", FormatTL(*cs.AvgProfitTRY), FormatTL(*none.AvgProfitTRY))
		}
		r.Findings = append(r.Findings, line)
		if len(r.Findings) >= 3 {
			break
		}
	}

	// Hava durumu: en yüksek ve en düşük doluluk.
	var best, worst *WeatherSummary
	for i := range s.Weather {
		w := &s.Weather[i]
		if w.AvgOccupancyPct == nil || w.TripCount < 3 {
			continue
		}
		if best == nil || *w.AvgOccupancyPct > *best.AvgOccupancyPct {
			best = w
		}
		if worst == nil || *w.AvgOccupancyPct < *worst.AvgOccupancyPct {
			worst = w
		}
	}
	if best != nil && worst != nil && best != worst {
		r.Findings = append(r.Findings, fmt.Sprintf("Doluluk %s günlerde %s, %s günlerde %s olarak gözlendi.",
			weatherNames[best.Category], formatPct(*best.AvgOccupancyPct), weatherNames[worst.Category], formatPct(*worst.AvgOccupancyPct)))
	}

	// Tahmin senaryoları.
	if f := s.Forecast; f != nil {
		if f.Confidence == "insufficient" || f.BestScenarioLabel == nil {
			r.Findings = append(r.Findings, fmt.Sprintf("%s için yeterli benzer tur yok (%d örnek); fiyat önerisi üretilmedi.", f.TripDate, f.SampleSize))
		} else {
			var cur, bst *ScenarioSummary
			for i := range f.Scenarios {
				if f.Scenarios[i].IsCurrent {
					cur = &f.Scenarios[i]
				}
				if f.Scenarios[i].Label == *f.BestScenarioLabel {
					bst = &f.Scenarios[i]
				}
			}
			if cur != nil && bst != nil {
				r.Findings = append(r.Findings, fmt.Sprintf("%s için mevcut fiyatta (%s) beklenen yolcu %d, doluluk %s (güven: %s, %d benzer tur).",
					f.TripDate, FormatTL(cur.UnitPriceTRY), cur.ExpectedPassengers, formatPct(cur.ExpectedOccupancyPct),
					confidenceNames[f.Confidence], f.SampleSize))
				if bst != cur && bst.ExpectedProfitTRY != nil && cur.ExpectedProfitTRY != nil {
					r.Recommendations = append(r.Recommendations, Recommendation{
						Title: fmt.Sprintf("%s fiyat senaryosunu değerlendirin", bst.Label),
						Reason: fmt.Sprintf("%s fiyatla beklenen kâr %s, mevcut fiyatta %s. Güven düzeyi %s; bu bir karar desteğidir, fiyat otomatik değişmez.",
							FormatTL(bst.UnitPriceTRY), FormatTL(*bst.ExpectedProfitTRY), FormatTL(*cur.ExpectedProfitTRY), confidenceNames[f.Confidence]),
					})
				} else if bst == cur {
					r.Recommendations = append(r.Recommendations, Recommendation{
						Title:  "Mevcut fiyatı koruyun",
						Reason: fmt.Sprintf("Senaryolar arasında en yüksek beklenen sonuç mevcut fiyatta (%s). Güven düzeyi %s.", FormatTL(cur.UnitPriceTRY), confidenceNames[f.Confidence]),
					})
				}
			}
		}
	}

	if gap >= 15 && wd != nil {
		r.Recommendations = append(r.Recommendations, Recommendation{
			Title:  "Hafta içi doluluğunu artırmaya odaklanın",
			Reason: fmt.Sprintf("Hafta içi doluluk hafta sonuna göre %s puan düşük. Hafta içi kampanyası veya fiyat senaryoları değerlendirilebilir.", strings.TrimPrefix(formatPct(gap), "%")),
		})
	}
	if s.Upcoming.TripCount > 0 && s.Upcoming.ExpectedOccupancyPct != nil && *s.Upcoming.ExpectedOccupancyPct < 40 {
		r.Recommendations = append(r.Recommendations, Recommendation{
			Title:  "Yaklaşan turların tanıtımını artırın",
			Reason: fmt.Sprintf("Yaklaşan turlarda rezervasyona dayalı doluluk %s. Tekne QR kodunu ve rezervasyon bağlantısını paylaşmak yardımcı olabilir.", formatPct(*s.Upcoming.ExpectedOccupancyPct)),
		})
	}
	if c.TripsMissingCosts > 0 || c.TripsMissingAttendance > 0 {
		r.Recommendations = append(r.Recommendations, Recommendation{
			Title:  "Eksik gider ve katılım bilgilerini tamamlayın",
			Reason: fmt.Sprintf("%d turda gider, %d turda katılım eksik. Eksik veriler kâr ve doluluk hesaplarına dahil edilemiyor.", c.TripsMissingCosts, c.TripsMissingAttendance),
		})
	}
	if len(r.Findings) == 0 {
		r.Findings = append(r.Findings, "Karşılaştırma yapmak için yeterli tamamlanmış tur verisi yok.")
	}
	if len(r.Recommendations) == 0 {
		r.Recommendations = append(r.Recommendations, Recommendation{
			Title:  "Veri toplamaya devam edin",
			Reason: "Tamamlanan turlarda katılım ve giderleri girdikçe karşılaştırmalar güçlenecek.",
		})
	}

	lims := []string{"Bu rapor kurallı analizle üretildi; AI yorumu içermez."}
	lims = append(lims, s.Warnings...)
	if s.Forecast != nil {
		lims = append(lims, s.Forecast.Limitations...)
	}
	r.Limitations = mergeUnique(lims, MandatoryLimitations(s))
	if len(r.Limitations) > maxLimitations+2 {
		r.Limitations = r.Limitations[:maxLimitations+2]
	}
	return r
}
