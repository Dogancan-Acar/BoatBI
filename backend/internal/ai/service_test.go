package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"tekneturu/backend/internal/analytics"
	"tekneturu/backend/internal/store"
)

type memRepo struct {
	rows []store.AIReport
}

func (m *memRepo) CachedAIReport(_ context.Context, boatID uuid.UUID, hash, source string, model *string) (*store.AIReport, error) {
	for i := len(m.rows) - 1; i >= 0; i-- {
		r := m.rows[i]
		sameModel := (r.ModelName == nil && model == nil) || (r.ModelName != nil && model != nil && *r.ModelName == *model)
		if r.BoatID == boatID && r.SummaryHash == hash && r.Source == source && sameModel {
			cp := r
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memRepo) InsertAIReport(_ context.Context, r store.AIReport) (store.AIReport, error) {
	r.ID = uuid.New()
	r.CreatedAt = time.Now().UTC()
	m.rows = append(m.rows, r)
	return r, nil
}

type fakeLLM struct {
	model string
	calls int
	rep   Report
	err   error
}

func (f *fakeLLM) Model() string { return f.model }
func (f *fakeLLM) Generate(_ context.Context, _ Summary) (Report, error) {
	f.calls++
	return f.rep, f.err
}

func sampleSummary() Summary {
	occ, wd, we := 70.0, 52.0, 88.0
	profit, bestProfit, curProfit := int64(360000), int64(22000), int64(18000)
	best := "-%10"
	return Summary{
		PromptVersion: PromptVersion,
		DataOrigin:    "synthetic",
		Range:         analytics.DateRange{From: "2026-05-01", To: "2026-12-18"},
		BoatCapacity:  50,
		Completed: CompletedSummary{
			TripCount:            60,
			RealizedOccupancyPct: &occ,
			ProfitTRY:            &profit,
		},
		DayTypes: []DayTypeSummary{
			{DayType: "weekday", TripCount: 40, AvgOccupancyPct: &wd},
			{DayType: "weekend", TripCount: 20, AvgOccupancyPct: &we},
		},
		Forecast: &ForecastSummary{
			TripDate:          "2026-12-24",
			DayType:           "weekday",
			Confidence:        "medium",
			SampleSize:        14,
			Capacity:          50,
			BestScenarioLabel: &best,
			Scenarios: []ScenarioSummary{
				{Label: "-%10", UnitPriceTRY: 1350, ExpectedPassengers: 36, ExpectedOccupancyPct: 72.0, ExpectedRevenueTRY: 48600, ExpectedProfitTRY: &bestProfit, SampleSize: 8},
				{Label: "Mevcut", UnitPriceTRY: 1500, ExpectedPassengers: 28, ExpectedOccupancyPct: 56.0, ExpectedRevenueTRY: 42000, ExpectedProfitTRY: &curProfit, SampleSize: 6, IsCurrent: true},
			},
		},
		Warnings: []string{analytics.SyntheticWarning},
	}
}

func TestServiceNotConfiguredUsesRulesAndCache(t *testing.T) {
	repo := &memRepo{}
	svc := NewService(repo, nil, "gemini-4-hydrogen", 50)
	req := Request{
		BoatID:     uuid.New(),
		RangeStart: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		RangeEnd:   time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
		Summary:    sampleSummary(),
	}

	r1, err := svc.Generate(context.Background(), req)
	if err != nil {
		t.Fatalf("Generate hatası: %v", err)
	}
	if r1.Source != SourceRules || r1.Label != LabelRules || r1.Cached || r1.ModelName != nil {
		t.Fatalf("beklenmeyen kurallı yanıt: %+v", r1)
	}
	if r1.FallbackReason == nil || *r1.FallbackReason != ReasonNotConfigured {
		t.Fatalf("not_configured nedeni bekleniyor: %v", r1.FallbackReason)
	}
	if !slices.Contains(r1.Report.Limitations, "Geçmiş veriler sentetiktir.") {
		t.Errorf("sentetik veri uyarısı sınırlamalarda olmalı: %+v", r1.Report.Limitations)
	}

	r2, err := svc.Generate(context.Background(), req)
	if err != nil {
		t.Fatalf("ikinci Generate hatası: %v", err)
	}
	if !r2.Cached || r2.ID != r1.ID {
		t.Fatalf("aynı özet önbellekten dönmeli: r1=%s r2=%s cached=%v", r1.ID, r2.ID, r2.Cached)
	}
}

func TestServiceLLMCacheFallbackAndDailyQuota(t *testing.T) {
	repo := &memRepo{}
	llm := &fakeLLM{
		model: "gemini-4-hydrogen",
		rep: Report{
			Overview:        "Hafta içi doluluk hafta sonundan düşük.",
			Findings:        []string{"Hafta içi %52, hafta sonu %88."},
			Recommendations: []Recommendation{{Title: "-%10 senaryosunu inceleyin", Reason: "Beklenen kâr daha yüksek."}},
			Limitations:     []string{"Geçmiş veriler sentetiktir."},
		},
	}
	svc := NewService(repo, llm, "gemini-4-hydrogen", 1)
	boatID := uuid.New()
	req := Request{
		BoatID:     boatID,
		RangeStart: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		RangeEnd:   time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
		Summary:    sampleSummary(),
	}

	// İlk çağrı LLM'e gider.
	r1, err := svc.Generate(context.Background(), req)
	if err != nil {
		t.Fatalf("Generate hatası: %v", err)
	}
	if r1.Source != SourceLLM || r1.Label != LabelLLM || r1.Cached || llm.calls != 1 {
		t.Fatalf("LLM yanıtı bekleniyor: %+v calls=%d", r1, llm.calls)
	}

	// Aynı özet önbellekten döner, kota harcamaz.
	r2, err := svc.Generate(context.Background(), req)
	if err != nil {
		t.Fatalf("önbellek hatası: %v", err)
	}
	if !r2.Cached || r2.ID != r1.ID || llm.calls != 1 {
		t.Fatalf("önbellekten dönmeliydi: cached=%v calls=%d", r2.Cached, llm.calls)
	}

	// Özet değiştiğinde günlük limit (1) dolduğu için kurallı analize düşmeli.
	req2 := req
	req2.Summary.BoatCapacity = 30
	r3, err := svc.Generate(context.Background(), req2)
	if err != nil {
		t.Fatalf("kota fallback hatası: %v", err)
	}
	if r3.Source != SourceRules || r3.FallbackReason == nil || *r3.FallbackReason != ReasonQuota {
		t.Fatalf("kota aşımında rules+quota bekleniyor: %+v", r3)
	}

	// LLM zaman aşımı durumunda kurallı analiz + timeout nedeni dönmeli.
	svc2 := NewService(&memRepo{}, &fakeLLM{model: "gemini-4-hydrogen", err: context.DeadlineExceeded}, "gemini-4-hydrogen", 10)
	r4, err := svc2.Generate(context.Background(), req)
	if err != nil {
		t.Fatalf("timeout fallback hatası: %v", err)
	}
	if r4.Source != SourceRules || r4.FallbackReason == nil || *r4.FallbackReason != ReasonTimeout {
		t.Fatalf("timeout fallback bekleniyor: %+v", r4)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGeminiClientParsingAndFallbackReasons(t *testing.T) {
	s := sampleSummary()

	t.Run("valid response and thinking part ignored", func(t *testing.T) {
		g := NewGemini("test-key", "gemini-4-hydrogen", "https://gemini.invalid/v1beta", 5*time.Second)
		g.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("x-goog-api-key") != "test-key" {
				t.Errorf("API anahtarı header eksik")
			}
			payload := map[string]any{
				"candidates": []map[string]any{{
					"content": map[string]any{
						"parts": []map[string]any{
							{"text": "düşünce", "thought": true},
							{"text": `{"overview":"Kısa özet.","findings":["Bulgu 1"],"recommendations":[{"title":"Öneri","reason":"Gerekçe"}],"limitations":[]}`},
						},
					},
				}},
			}
			b, _ := json.Marshal(payload)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
		})}
		rep, err := g.Generate(context.Background(), s)
		if err != nil {
			t.Fatalf("beklenmeyen hata: %v", err)
		}
		if rep.Overview != "Kısa özet." || len(rep.Findings) != 1 || len(rep.Limitations) < 2 {
			t.Fatalf("zorunlu sınırlamalar ve alanlar eksik: %+v", rep)
		}
	})

	t.Run("http 401 maps to auth reason", func(t *testing.T) {
		g := NewGemini("bad-key", "gemini-4-hydrogen", "https://gemini.invalid/v1beta", 5*time.Second)
		g.HTTP = &http.Client{Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 401, Body: io.NopCloser(bytes.NewBufferString(`{"error":{"code":401,"status":"UNAUTHENTICATED"}}`))}, nil
		})}
		_, err := g.Generate(context.Background(), s)
		if ReasonOf(err) != ReasonAuth {
			t.Fatalf("auth nedeni bekleniyor, gelen: %s (%v)", ReasonOf(err), err)
		}
	})

	t.Run("network error maps cleanly", func(t *testing.T) {
		g := NewGemini("k", "gemini-4-hydrogen", "https://gemini.invalid/v1beta", 5*time.Second)
		g.HTTP = &http.Client{Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		})}
		_, err := g.Generate(context.Background(), s)
		if ReasonOf(err) != ReasonError {
			t.Fatalf("error nedeni bekleniyor, gelen: %s", ReasonOf(err))
		}
	})
}
