package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"tekneturu/backend/internal/ai"
	"tekneturu/backend/internal/analytics"
	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
	"tekneturu/backend/internal/store"
)

// CSV ve panel aynı tekne kapsamını ve varsayılan tarih aralığını kullanır.
func (s *server) analysisFilter(c *gin.Context, today time.Time) (store.TripFilter, error) {
	var f store.TripFilter
	id, err := queryUUID(c, "boat_id")
	if err != nil {
		return f, err
	}
	from, to, err := dateRange(c, dates.AddDays(today, -365), dates.AddDays(today, 14))
	if err != nil {
		return f, err
	}
	op := operator(c)
	if id != nil {
		if _, err = s.db.BoatForOperator(c.Request.Context(), op, *id); err != nil {
			return f, err
		}
	}
	return store.TripFilter{OperatorID: &op, BoatID: id, From: &from, To: &to}, nil
}

func (s *server) buildOverview(c *gin.Context, f store.TripFilter, today time.Time) (analytics.Overview, error) {
	f.ExcludeCancelled = true
	trips, err := s.db.ListTrips(c.Request.Context(), f)
	if err != nil {
		return analytics.Overview{}, err
	}
	in := analytics.OverviewInput{Trips: trips, Today: today, From: *f.From, To: *f.To}
	// Tarih sıralı aynı sorgudan seçerek filtreyi ve doluluk anını koru.
	for i := range trips {
		if trips[i].Status == domain.TripScheduled && !trips[i].TripDate.Before(today) {
			in.NextTrip = &trips[i]
			break
		}
	}
	return analytics.BuildOverview(in), nil
}

func (s *server) overview(c *gin.Context) error {
	today := s.clock.Today()
	f, err := s.analysisFilter(c, today)
	if err != nil {
		return err
	}
	result, err := s.buildOverview(c, f, today)
	if err != nil {
		return err
	}
	writeData(c, http.StatusOK, result)
	return nil
}

func (s *server) buildForecast(c *gin.Context, boat domain.Boat, date time.Time) (*analytics.Forecast, error) {
	op := operator(c)
	ctx := c.Request.Context()
	trips, err := s.db.ListTrips(ctx, store.TripFilter{OperatorID: &op, BoatID: &boat.ID, To: &date})
	if err != nil {
		return nil, err
	}
	in := analytics.ForecastInput{Boat: boat, TargetDate: date, History: trips}
	targetSeason := dates.Season(date)
	targetDayType := dates.DayType(date)
	var sameSeasonFallback, anySeasonFallback int64
	for i := len(trips) - 1; i >= 0; i-- {
		t := &trips[i]
		if t.TripDate.Equal(date) {
			in.Trip = t
			break
		}
		if t.Status == domain.TripCancelled || t.DayType() != targetDayType {
			continue
		}
		if anySeasonFallback == 0 {
			anySeasonFallback = t.UnitPriceKurus
		}
		if sameSeasonFallback == 0 && dates.Season(t.TripDate) == targetSeason {
			sameSeasonFallback = t.UnitPriceKurus
		}
	}
	if in.Trip == nil {
		if sameSeasonFallback > 0 {
			in.FallbackPriceKurus = sameSeasonFallback
		} else {
			in.FallbackPriceKurus = anySeasonFallback
		}
	}
	result := analytics.BuildForecast(in)
	return &result, nil
}

func (s *server) forecast(c *gin.Context) error {
	fields := apperr.Fields{}
	id := parseUUIDField(fields, "boat_id", c.Query("boat_id"), true)
	date := parseDateField(fields, "date", c.Query("date"), true)
	if date != nil && date.Before(s.clock.Today()) {
		fields.Add("date", "Bugün veya ileri bir tarih seçin.")
	}
	if err := fields.Err(); err != nil {
		return err
	}
	boat, err := s.db.BoatForOperator(c.Request.Context(), operator(c), *id)
	if err != nil {
		return err
	}
	result, err := s.buildForecast(c, boat, *date)
	if err != nil {
		return err
	}
	writeData(c, http.StatusOK, result)
	return nil
}

func (s *server) generateReport(c *gin.Context) error {
	var body struct {
		BoatID       string `json:"boat_id"`
		From         string `json:"from"`
		To           string `json:"to"`
		ForecastDate string `json:"forecast_date"`
	}
	if err := bindJSON(c, &body); err != nil {
		return err
	}
	fields := apperr.Fields{}
	today := s.clock.Today()
	id := parseUUIDField(fields, "boat_id", body.BoatID, true)
	from := parseDateField(fields, "from", body.From, false)
	to := parseDateField(fields, "to", body.To, false)
	date := parseDateField(fields, "forecast_date", body.ForecastDate, false)
	if date != nil && date.Before(today) {
		fields.Add("forecast_date", "Bugün veya ileri bir tarih seçin.")
	}
	if from == nil {
		from = new(dates.AddDays(today, -365))
	}
	if to == nil {
		to = new(dates.AddDays(today, 14))
	}
	if to.Before(*from) {
		fields.Add("to", "Bitiş tarihi başlangıçtan önce olamaz.")
	}
	if to.Sub(*from) > 5*366*24*time.Hour {
		fields.Add("from", "Tarih aralığı en fazla 5 yıl olabilir.")
	}
	if err := fields.Err(); err != nil {
		return err
	}
	op := operator(c)
	ctx := c.Request.Context()
	boat, err := s.db.BoatForOperator(ctx, op, *id)
	if err != nil {
		return err
	}
	ov, err := s.buildOverview(c, store.TripFilter{OperatorID: &op, BoatID: id, From: from, To: to}, today)
	if err != nil {
		return err
	}
	var fc *analytics.Forecast
	if date != nil {
		fc, err = s.buildForecast(c, boat, *date)
		if err != nil {
			return err
		}
	}
	result, err := s.reports.Generate(ctx, ai.Request{BoatID: *id, RangeStart: *from, RangeEnd: *to, ForecastDate: date, Summary: ai.BuildSummary(ov, fc, boat.Capacity)})
	if err != nil {
		return err
	}
	writeData(c, http.StatusOK, result)
	return nil
}

func (s *server) latestReport(c *gin.Context) error {
	id, err := queryUUID(c, "boat_id")
	if err != nil {
		return err
	}
	op := operator(c)
	ctx := c.Request.Context()
	if id != nil {
		if _, err = s.db.BoatForOperator(ctx, op, *id); err != nil {
			return err
		}
	}
	report, err := s.db.LatestAIReport(ctx, op, id)
	if err != nil {
		return err
	}
	if report == nil {
		writeData(c, http.StatusOK, nil)
		return nil
	}
	result, err := ai.ToResponse(*report, true)
	if err != nil {
		return err
	}
	writeData(c, http.StatusOK, result)
	return nil
}
