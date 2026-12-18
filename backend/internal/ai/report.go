package ai

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

type Recommendation struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// Report, hem LLM hem kurallı analizin ortak çıktı şeması.
type Report struct {
	Overview        string           `json:"overview"`
	Findings        []string         `json:"findings"`
	Recommendations []Recommendation `json:"recommendations"`
	Limitations     []string         `json:"limitations"`
}

const (
	maxOverviewRunes = 1500
	maxItemRunes     = 500
	maxTitleRunes    = 120
	maxFindings      = 6
	maxRecs          = 5
	maxLimitations   = 8
)

// MandatoryLimitations, her rapora eklenen sınırlamalar (LLM atlasa bile).
func MandatoryLimitations(s Summary) []string {
	out := []string{"Korelasyon nedensellik değildir; öneriler karar desteğidir."}
	if s.DataOrigin == "synthetic" || s.DataOrigin == "mixed" {
		out = append(out, "Geçmiş veriler sentetiktir.")
	}
	return out
}

// ParseLLMReport, model çıktısını ayrıştırır ve doğrular. Uyumsuzsa hata döner.
func ParseLLMReport(text string, s Summary) (Report, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		text = text[i : j+1]
	}
	var r Report
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		return r, errors.New("yanıt JSON değil")
	}
	r.Overview = strings.TrimSpace(r.Overview)
	if r.Overview == "" || utf8.RuneCountInString(r.Overview) > maxOverviewRunes {
		return r, errors.New("overview boş veya çok uzun")
	}
	r.Findings = cleanList(r.Findings, maxFindings)
	if len(r.Findings) == 0 {
		return r, errors.New("findings boş")
	}
	recs := make([]Recommendation, 0, len(r.Recommendations))
	for _, rec := range r.Recommendations {
		rec.Title, rec.Reason = strings.TrimSpace(rec.Title), strings.TrimSpace(rec.Reason)
		if rec.Title == "" || rec.Reason == "" {
			continue
		}
		rec.Title = truncate(rec.Title, maxTitleRunes)
		rec.Reason = truncate(rec.Reason, maxItemRunes)
		recs = append(recs, rec)
		if len(recs) == maxRecs {
			break
		}
	}
	r.Recommendations = recs
	r.Limitations = mergeUnique(cleanList(r.Limitations, maxLimitations), MandatoryLimitations(s))
	return r, nil
}

func cleanList(in []string, max int) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, truncate(s, maxItemRunes))
			if len(out) == max {
				break
			}
		}
	}
	return out
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}

func mergeUnique(lists ...[]string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, l := range lists {
		for _, s := range l {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}
