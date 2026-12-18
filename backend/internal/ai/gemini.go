package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Fallback nedenleri (API sözleşmesi).
const (
	ReasonNotConfigured   = "not_configured"
	ReasonTimeout         = "timeout"
	ReasonQuota           = "quota"
	ReasonAuth            = "auth"
	ReasonInvalidResponse = "invalid_response"
	ReasonError           = "error"
)

// FailError, LLM çağrısının neden başarısız olduğunu sınıflandırır.
type FailError struct {
	Reason string
	Err    error
}

func (e *FailError) Error() string { return e.Reason + ": " + e.Err.Error() }
func (e *FailError) Unwrap() error { return e.Err }

func fail(reason string, format string, args ...any) *FailError {
	return &FailError{Reason: reason, Err: fmt.Errorf(format, args...)}
}

// ReasonOf, hatadan fallback nedenini çıkarır.
func ReasonOf(err error) string {
	var fe *FailError
	if errors.As(err, &fe) {
		return fe.Reason
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ReasonTimeout
	}
	return ReasonError
}

// LLM, rapor üreten model arayüzü (testlerde sahte uygulama kullanılabilir).
type LLM interface {
	Model() string
	Generate(ctx context.Context, s Summary) (Report, error)
}

// Gemini, Google Gemini API REST istemcisi (generateContent).
type Gemini struct {
	APIKey  string
	ModelID string
	BaseURL string
	Timeout time.Duration
	HTTP    *http.Client
}

func NewGemini(apiKey, model, baseURL string, timeout time.Duration) *Gemini {
	return &Gemini{APIKey: apiKey, ModelID: model, BaseURL: strings.TrimRight(baseURL, "/"), Timeout: timeout,
		HTTP: &http.Client{}}
}

func (g *Gemini) Model() string { return g.ModelID }

const systemPrompt = `Sen Fethiye'de günlük tur yapan küçük tekne işletmelerine yardımcı olan bir veri analisti asistanısın.
Kurallar:
- Yalnız sana verilen JSON özetindeki sayıları ve istatistikleri yorumla. Yeni sayı, fiyat, yüzde veya tahmin uydurma; yeni hesap yapma.
- Örnek sayısını (sample_size), güven düzeyini (confidence) ve uyarıları dikkate al; az örnekte temkinli ol.
- Korelasyonu nedensellik gibi sunma. Kesin olmayan neden-sonuç iddiasında bulunma.
- Veriler sentetikse bunu sınırlamalarda belirt.
- Fiyatı değiştirme talimatı verme; öneriler karar desteğidir.
- Tutarlar TL'dir. Türkçe, kısa ve anlaşılır yaz.
Çıktı yalnız şu JSON olmalı: {"overview": string (en fazla 3 cümle), "findings": [string] (en fazla 5), "recommendations": [{"title": string, "reason": string}] (en fazla 4), "limitations": [string] (en fazla 4)}.`

var responseSchema = map[string]any{
	"type": "OBJECT",
	"properties": map[string]any{
		"overview": map[string]any{"type": "STRING"},
		"findings": map[string]any{"type": "ARRAY", "items": map[string]any{"type": "STRING"}},
		"recommendations": map[string]any{"type": "ARRAY", "items": map[string]any{
			"type": "OBJECT",
			"properties": map[string]any{
				"title":  map[string]any{"type": "STRING"},
				"reason": map[string]any{"type": "STRING"},
			},
			"required": []string{"title", "reason"},
		}},
		"limitations": map[string]any{"type": "ARRAY", "items": map[string]any{"type": "STRING"}},
	},
	"required": []string{"overview", "findings", "recommendations", "limitations"},
}

type geminiPart struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
}

type geminiError struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

func (g *Gemini) buildRequest(s Summary, full bool) ([]byte, error) {
	summaryJSON, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	gen := map[string]any{
		"responseMimeType": "application/json",
		"maxOutputTokens":  2048,
		"temperature":      0.2,
	}
	if full {
		gen["responseSchema"] = responseSchema
		gen["thinkingConfig"] = map[string]any{"thinkingLevel": "low"}
	}
	body := map[string]any{
		"systemInstruction": geminiContent{Parts: []geminiPart{{Text: systemPrompt}}},
		"contents": []geminiContent{{Role: "user", Parts: []geminiPart{{
			Text: "Tekne işletmesinin toplulaştırılmış veri özeti (JSON):\n" + string(summaryJSON),
		}}}},
		"generationConfig": gen,
	}
	return json.Marshal(body)
}

// Generate, raporu üretir. Sınırlı retry: 400'de (desteklenmeyen ayar) sade yapılandırmayla,
// 5xx'te bir kez yeniden dener. Toplam süre Timeout ile sınırlıdır.
func (g *Gemini) Generate(ctx context.Context, s Summary) (Report, error) {
	if g.APIKey == "" {
		return Report{}, fail(ReasonNotConfigured, "GEMINI_API_KEY tanımlı değil")
	}
	ctx, cancel := context.WithTimeout(ctx, g.Timeout)
	defer cancel()

	full := true
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		text, status, err := g.call(ctx, s, full)
		if err == nil {
			r, perr := ParseLLMReport(text, s)
			if perr != nil {
				return Report{}, fail(ReasonInvalidResponse, "%v", perr)
			}
			return r, nil
		}
		lastErr = err
		var fe *FailError
		if !errors.As(err, &fe) {
			return Report{}, err
		}
		switch {
		case status == http.StatusBadRequest && full && fe.Reason == ReasonError:
			full = false // thinkingConfig/responseSchema desteklenmiyor olabilir
		case status >= 500 && attempt == 0:
			select {
			case <-ctx.Done():
				return Report{}, fail(ReasonTimeout, "zaman aşımı")
			case <-time.After(500 * time.Millisecond):
			}
		default:
			return Report{}, err
		}
	}
	return Report{}, lastErr
}

func (g *Gemini) call(ctx context.Context, s Summary, full bool) (string, int, error) {
	body, err := g.buildRequest(s, full)
	if err != nil {
		return "", 0, fail(ReasonError, "istek oluşturulamadı: %v", err)
	}
	url := fmt.Sprintf("%s/models/%s:generateContent", g.BaseURL, g.ModelID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", 0, fail(ReasonError, "istek oluşturulamadı: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.APIKey)

	resp, err := g.HTTP.Do(req)
	if err != nil {
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			return "", 0, fail(ReasonTimeout, "Gemini zaman aşımı")
		}
		return "", 0, fail(ReasonError, "Gemini'ye ulaşılamadı")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", resp.StatusCode, fail(ReasonTimeout, "Gemini zaman aşımı")
		}
		return "", resp.StatusCode, fail(ReasonError, "yanıt okunamadı")
	}

	if resp.StatusCode != http.StatusOK {
		var ge geminiError
		_ = json.Unmarshal(raw, &ge)
		msg := ge.Error.Status + " " + ge.Error.Message
		switch {
		case resp.StatusCode == http.StatusTooManyRequests || ge.Error.Status == "RESOURCE_EXHAUSTED":
			return "", resp.StatusCode, fail(ReasonQuota, "Gemini kota/limit: %s", ge.Error.Status)
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden ||
			strings.Contains(msg, "API_KEY_INVALID") || strings.Contains(msg, "API key not valid"):
			return "", resp.StatusCode, fail(ReasonAuth, "Gemini yetkilendirme hatası (HTTP %d)", resp.StatusCode)
		default:
			return "", resp.StatusCode, fail(ReasonError, "Gemini HTTP %d %s", resp.StatusCode, ge.Error.Status)
		}
	}

	var gr geminiResponse
	if err := json.Unmarshal(raw, &gr); err != nil {
		return "", resp.StatusCode, fail(ReasonInvalidResponse, "Gemini yanıtı çözümlenemedi")
	}
	if len(gr.Candidates) == 0 {
		reason := ""
		if gr.PromptFeedback != nil {
			reason = gr.PromptFeedback.BlockReason
		}
		return "", resp.StatusCode, fail(ReasonInvalidResponse, "Gemini aday yanıt döndürmedi %s", reason)
	}
	var sb strings.Builder
	for _, p := range gr.Candidates[0].Content.Parts {
		if !p.Thought {
			sb.WriteString(p.Text)
		}
	}
	if sb.Len() == 0 {
		return "", resp.StatusCode, fail(ReasonInvalidResponse, "Gemini boş yanıt döndürdü (%s)", gr.Candidates[0].FinishReason)
	}
	return sb.String(), resp.StatusCode, nil
}
