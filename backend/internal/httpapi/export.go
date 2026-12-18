package httpapi

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
)

// Kullanıcı metni Excel'de formül olarak yürütülmemeli.
func csvText(v string) string {
	if first := strings.TrimSpace(v); first != "" && strings.ContainsAny(first[:1], "=+-@") {
		return "'" + v
	}
	return v
}

func csvValue[T any](v *T) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(*v)
}

func (s *server) exportTrips(c *gin.Context) error {
	f, err := s.analysisFilter(c, s.clock.Today())
	if err != nil {
		return err
	}
	trips, err := s.db.ListTrips(c.Request.Context(), f)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write([]string{"trip_id", "boat_id", "boat_name", "trip_date", "day_type", "status", "data_origin", "capacity", "unit_price_kurus", "campaign", "discount_percent", "reserved_passengers", "remaining", "booked_amount_kurus", "attended_passengers", "revenue_kurus", "cost_kurus", "profit_kurus", "weather", "temperature_c", "wind_kmh", "holiday"}); err != nil {
		return err
	}
	for _, t := range trips {
		var revenue, cost, profit string
		if t.Costs != nil {
			cost = strconv.FormatInt(t.Costs.Total(), 10)
		}
		if t.Status == domain.TripCompleted {
			revenue = csvValue(t.RealizedRevenue())
			profit = csvValue(t.Profit())
		}
		if err := w.Write([]string{
			t.ID.String(), t.BoatID.String(), csvText(t.BoatName), dates.Format(t.TripDate), t.DayType(), t.Status, t.DataOrigin,
			strconv.Itoa(t.Capacity), strconv.FormatInt(t.UnitPriceKurus, 10), csvText(csvValue(t.CampaignName)), csvValue(t.CampaignPercent),
			strconv.Itoa(t.ReservedPassengers), strconv.Itoa(t.Remaining()), strconv.FormatInt(t.BookedAmountKurus, 10), csvValue(t.AttendedPassengers()),
			revenue, cost, profit, csvValue(t.WeatherCategory), csvValue(t.TemperatureC), csvValue(t.WindKmh), strconv.FormatBool(t.Holiday),
		}); err != nil {
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	c.Header("Content-Disposition", `attachment; filename="trips.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
	return nil
}
