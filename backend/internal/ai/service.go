package ai

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"tekneturu/backend/internal/store"
)

const (
	SourceLLM   = "llm"
	SourceRules = "rules"
	LabelLLM    = "Gemini analizi"
	LabelRules  = "Kurallı analiz — AI erişilemedi"
)

// Repo, rapor kalıcılığı için gereken store metotları.
type Repo interface {
	CachedAIReport(ctx context.Context, boatID uuid.UUID, hash, source string, model *string) (*store.AIReport, error)
	InsertAIReport(ctx context.Context, r store.AIReport) (store.AIReport, error)
}

// Response, API sözleşmesindeki rapor nesnesi.
type Response struct {
	ID             uuid.UUID `json:"id"`
	BoatID         uuid.UUID `json:"boat_id"`
	Source         string    `json:"source"`
	Label          string    `json:"label"`
	ModelName      *string   `json:"model_name"`
	Cached         bool      `json:"cached"`
	FallbackReason *string   `json:"fallback_reason"`
	CreatedAt      time.Time `json:"created_at"`
	Report         Report    `json:"report"`
}

func ToResponse(r store.AIReport, cached bool) (Response, error) {
	resp := Response{ID: r.ID, BoatID: r.BoatID, Source: r.Source, ModelName: r.ModelName, Cached: cached,
		FallbackReason: r.FallbackReason, CreatedAt: r.CreatedAt.UTC()}
	if r.Source == SourceLLM {
		resp.Label = LabelLLM
	} else {
		resp.Label = LabelRules
		resp.ModelName = nil
	}
	if err := json.Unmarshal(r.OutputJSON, &resp.Report); err != nil {
		return resp, err
	}
	return resp, nil
}

// Service, önbellek → LLM → kurallı analiz akışını yönetir.
type Service struct {
	repo       Repo
	llm        LLM // nil ise yapılandırılmamış
	model      string
	dailyLimit int

	mu       sync.Mutex
	day      string
	dayCount int
	now      func() time.Time
}

func NewService(repo Repo, llm LLM, model string, dailyLimit int) *Service {
	return &Service{repo: repo, llm: llm, model: model, dailyLimit: dailyLimit, now: time.Now}
}

// allowLLMCall, günlük LLM çağrı limitini uygular.
func (s *Service) allowLLMCall() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.now().UTC().Format("2006-01-02")
	if d != s.day {
		s.day, s.dayCount = d, 0
	}
	if s.dailyLimit > 0 && s.dayCount >= s.dailyLimit {
		return false
	}
	s.dayCount++
	return true
}

type Request struct {
	BoatID       uuid.UUID
	RangeStart   time.Time
	RangeEnd     time.Time
	ForecastDate *time.Time
	Summary      Summary
}

func (s *Service) Generate(ctx context.Context, req Request) (Response, error) {
	hash := Hash(req.Summary, s.model)
	inputJSON, err := json.Marshal(req.Summary)
	if err != nil {
		return Response{}, err
	}
	base := store.AIReport{BoatID: req.BoatID, RangeStart: req.RangeStart, RangeEnd: req.RangeEnd,
		ForecastDate: req.ForecastDate, SummaryHash: hash, InputSummary: inputJSON}

	reason := ReasonNotConfigured
	if s.llm != nil {
		model := s.llm.Model()
		cached, err := s.repo.CachedAIReport(ctx, req.BoatID, hash, SourceLLM, &model)
		if err != nil {
			return Response{}, err
		}
		if cached != nil {
			return ToResponse(*cached, true)
		}
		if !s.allowLLMCall() {
			reason = ReasonQuota
		} else {
			rep, err := s.llm.Generate(ctx, req.Summary)
			if err == nil {
				out, _ := json.Marshal(rep)
				rec := base
				rec.Source, rec.ModelName, rec.OutputJSON = SourceLLM, &model, out
				saved, err := s.repo.InsertAIReport(ctx, rec)
				if err != nil {
					return Response{}, err
				}
				return ToResponse(saved, false)
			}
			reason = ReasonOf(err)
			slog.Warn("Gemini çağrısı başarısız; kurallı analize geçiliyor", "reason", reason, "error", err.Error())
		}
	} else {
		// Yapılandırılmamışsa aynı özet için önceki kurallı rapor yeniden kullanılır.
		cached, err := s.repo.CachedAIReport(ctx, req.BoatID, hash, SourceRules, nil)
		if err != nil {
			return Response{}, err
		}
		if cached != nil && cached.FallbackReason != nil && *cached.FallbackReason == ReasonNotConfigured {
			return ToResponse(*cached, true)
		}
	}

	out, _ := json.Marshal(RulesReport(req.Summary))
	rec := base
	rec.Source, rec.OutputJSON, rec.FallbackReason = SourceRules, out, &reason
	saved, err := s.repo.InsertAIReport(ctx, rec)
	if err != nil {
		return Response{}, err
	}
	return ToResponse(saved, false)
}
