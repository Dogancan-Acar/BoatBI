package httpapi

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
	"tekneturu/backend/internal/holidays"
	"tekneturu/backend/internal/store"
)

// boatData, admin tekne nesnesi. booking_url QR kodunda kullanılan mutlak bağlantıdır.
func boatData(b domain.Boat, baseURL string) gin.H {
	data := gin.H{
		"id": b.ID, "name": b.Name, "slug": b.Slug, "capacity": b.Capacity,
		"is_active": b.IsActive, "booking_path": b.BookingPath(),
		"created_at": b.CreatedAt.UTC(),
	}
	if baseURL != "" {
		data["booking_url"] = baseURL + b.BookingPath()
	}
	return data
}

func (s *server) listBoats(c *gin.Context) error {
	boats, err := s.db.ListBoats(c.Request.Context(), operator(c))
	if err != nil {
		return err
	}
	base := s.bookingBaseURL(c.Request)
	out := make([]gin.H, len(boats))
	for i, b := range boats {
		out[i] = boatData(b, base)
	}
	writeData(c, 200, out)
	return nil
}

func validateName(fields apperr.Fields, raw string) string {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n < 2 || n > 80 || strings.ContainsRune(name, 0) {
		fields.Add("name", "Ad 2 ile 80 karakter arasında olmalı.")
	}
	return name
}

func (s *server) createBoat(c *gin.Context) error {
	var req struct {
		Name     string `json:"name"`
		Capacity int    `json:"capacity"`
	}
	if err := bindJSON(c, &req); err != nil {
		return err
	}
	fields := apperr.Fields{}
	name := validateName(fields, req.Name)
	if req.Capacity < domain.MinBoatCapacity || req.Capacity > domain.MaxBoatCapacity {
		fields.Add("capacity", "Tekne kapasitesi 1 ile 500 arasında olmalı.")
	}
	if err := fields.Err(); err != nil {
		return err
	}
	b, err := s.db.CreateBoat(c.Request.Context(), operator(c), name, req.Capacity)
	if err != nil {
		return err
	}
	writeData(c, 201, boatData(b, s.bookingBaseURL(c.Request)))
	return nil
}

func (s *server) publicBoat(c *gin.Context) error {
	b, err := s.db.PublicBoat(c.Request.Context(), c.Param("slug"))
	if err != nil {
		return err
	}
	writeData(c, 200, gin.H{"id": b.ID, "name": b.Name, "slug": b.Slug, "capacity": b.Capacity, "operator_name": b.OperatorName})
	return nil
}

func campaignData(v domain.Campaign) gin.H {
	return gin.H{"id": v.ID, "boat_id": v.BoatID, "name": v.Name, "kind": v.Kind,
		"discount_percent": v.DiscountPercent, "start_date": dates.Format(v.StartDate), "end_date": dates.Format(v.EndDate)}
}

func (s *server) listCampaigns(c *gin.Context) error {
	boat, err := queryUUID(c, "boat_id")
	if err != nil {
		return err
	}
	rows, err := s.db.ListCampaigns(c.Request.Context(), operator(c), boat)
	if err != nil {
		return err
	}
	out := make([]gin.H, len(rows))
	for i, v := range rows {
		out[i] = campaignData(v)
	}
	writeData(c, 200, out)
	return nil
}

func (s *server) createCampaign(c *gin.Context) error {
	var req struct {
		BoatID   string `json:"boat_id"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		Discount *int   `json:"discount_percent"`
		Start    string `json:"start_date"`
		End      string `json:"end_date"`
	}
	if err := bindJSON(c, &req); err != nil {
		return err
	}
	fields := apperr.Fields{}
	boat := parseUUIDField(fields, "boat_id", req.BoatID, true)
	name := validateName(fields, req.Name)
	from := parseDateField(fields, "start_date", req.Start, true)
	to := parseDateField(fields, "end_date", req.End, true)
	if from != nil && to != nil && to.Before(*from) {
		fields.Add("end_date", "Bitiş tarihi başlangıçtan önce olamaz.")
	}
	if !domain.Contains(domain.CampaignKinds, req.Kind) {
		fields.Add("kind", "Geçersiz kampanya türü.")
	}
	if req.Discount == nil || *req.Discount < 0 || *req.Discount > 100 {
		fields.Add("discount_percent", "İndirim oranı 0 ile 100 arasında olmalı.")
	}
	if err := fields.Err(); err != nil {
		return err
	}
	v, err := s.db.CreateCampaign(c.Request.Context(), operator(c), domain.Campaign{
		BoatID: *boat, Name: name, Kind: req.Kind, DiscountPercent: *req.Discount, StartDate: *from, EndDate: *to,
	})
	if err != nil {
		return err
	}
	writeData(c, 201, campaignData(v))
	return nil
}

// Müşteriye yalnızca rezervasyon için gerekli alanlar döner.
func publicTripData(t domain.Trip) gin.H {
	var campaign gin.H
	if t.CampaignID != nil {
		campaign = gin.H{"name": t.CampaignName, "discount_percent": t.CampaignPercent}
	}
	return gin.H{"trip_id": t.ID, "trip_date": dates.Format(t.TripDate), "day_type": t.DayType(),
		"capacity": t.Capacity, "remaining": t.Remaining(), "unit_price_kurus": t.UnitPriceKurus, "campaign": campaign}
}

func (s *server) publicTrips(c *gin.Context) error {
	ctx := c.Request.Context()
	b, err := s.db.PublicBoat(ctx, c.Param("slug"))
	if err != nil {
		return err
	}
	from := s.clock.Today()
	to := dates.AddDays(from, 13)
	rows, err := s.db.ListTrips(ctx, store.TripFilter{BoatID: &b.ID, ActiveBoatOnly: true,
		From: &from, To: &to, Status: domain.TripScheduled})
	if err != nil {
		return err
	}
	out := make([]gin.H, len(rows))
	for i, t := range rows {
		out[i] = publicTripData(t)
	}
	writeData(c, 200, out)
	return nil
}

func tripData(t domain.Trip) gin.H {
	var campaign, weather, costs gin.H
	if t.CampaignID != nil {
		campaign = gin.H{"id": t.CampaignID, "name": t.CampaignName, "discount_percent": t.CampaignPercent}
	}
	if t.WeatherCategory != nil {
		weather = gin.H{"category": t.WeatherCategory, "temperature_c": t.TemperatureC, "wind_kmh": t.WindKmh}
	}
	if v := t.Costs; v != nil {
		costs = gin.H{"fuel_kurus": v.FuelKurus, "food_kurus": v.FoodKurus, "staff_kurus": v.StaffKurus,
			"other_kurus": v.OtherKurus, "total_kurus": v.Total()}
	}
	return gin.H{
		"id": t.ID, "boat_id": t.BoatID, "boat_name": t.BoatName, "trip_date": dates.Format(t.TripDate),
		"day_type": t.DayType(), "status": t.Status, "capacity": t.Capacity, "unit_price_kurus": t.UnitPriceKurus,
		"campaign": campaign, "reserved_passengers": t.ReservedPassengers, "remaining": t.Remaining(),
		"attended_passengers": t.AttendedPassengers(), "booked_amount_kurus": t.BookedAmountKurus,
		"weather": weather, "holiday": t.Holiday, "costs": costs, "data_origin": t.DataOrigin,
	}
}

func (s *server) listTrips(c *gin.Context) error {
	op := operator(c)
	boat, err := queryUUID(c, "boat_id")
	if err != nil {
		return err
	}
	today := s.clock.Today()
	from, to, err := dateRange(c, dates.AddDays(today, -30), dates.AddDays(today, 30))
	if err != nil {
		return err
	}
	status := c.Query("status")
	if status != "" && !domain.Contains(domain.TripStatuses, status) {
		return apperr.ValidationField("status", "Geçersiz tur durumu.")
	}
	rows, err := s.db.ListTrips(c.Request.Context(), store.TripFilter{
		OperatorID: &op, BoatID: boat, From: &from, To: &to, Status: status,
	})
	if err != nil {
		return err
	}
	out := make([]gin.H, len(rows))
	for i, t := range rows {
		out[i] = tripData(t)
	}
	writeData(c, 200, out)
	return nil
}

func (s *server) validateTripCampaign(c *gin.Context, id, boatID uuid.UUID, date time.Time) error {
	campaign, err := s.db.CampaignForOperator(c.Request.Context(), operator(c), id)
	if err != nil {
		return err
	}
	if campaign.BoatID != boatID || date.Before(campaign.StartDate) || date.After(campaign.EndDate) {
		return apperr.ValidationField("campaign_id", "Kampanya seçilen tekne ve tur tarihi için geçerli değil.")
	}
	return nil
}

func validateTripPrice(fields apperr.Fields, price *int64) {
	if price == nil || *price < 1 || *price > domain.MaxUnitPriceKrs {
		fields.Add("unit_price_kurus", "Kişi başı fiyat 0,01 TL ile 1.000.000 TL arasında olmalı.")
	}
}

func (s *server) createTrip(c *gin.Context) error {
	var req struct {
		BoatID   string  `json:"boat_id"`
		Date     string  `json:"trip_date"`
		Price    *int64  `json:"unit_price_kurus"`
		Campaign *string `json:"campaign_id"`
		Capacity *int    `json:"capacity"`
	}
	if err := bindJSON(c, &req); err != nil {
		return err
	}
	fields := apperr.Fields{}
	boatID := parseUUIDField(fields, "boat_id", req.BoatID, true)
	date := parseDateField(fields, "trip_date", req.Date, true)
	if date != nil && date.Before(s.clock.Today()) {
		fields.Add("trip_date", "Geçmiş bir güne tur planlanamaz.")
	}
	validateTripPrice(fields, req.Price)
	var campaign *uuid.UUID
	if req.Campaign != nil {
		campaign = parseUUIDField(fields, "campaign_id", *req.Campaign, true)
	}
	if err := fields.Err(); err != nil {
		return err
	}
	ctx, op := c.Request.Context(), operator(c)
	boat, err := s.db.BoatForOperator(ctx, op, *boatID)
	if err != nil {
		return err
	}
	if !boat.IsActive {
		return apperr.ValidationField("boat_id", "Pasif tekneye tur eklenemez.")
	}
	if req.Capacity != nil && (*req.Capacity < 1 || *req.Capacity > boat.Capacity) {
		return apperr.ValidationField("capacity", "Kapasite en az 1 olmalı ve tekne kapasitesini aşmamalı.")
	}
	if campaign != nil {
		if err := s.validateTripCampaign(c, *campaign, *boatID, *date); err != nil {
			return err
		}
	}
	t, err := s.db.CreateTrip(ctx, op, store.CreateTripInput{BoatID: *boatID, TripDate: *date,
		UnitPriceKurus: *req.Price, CampaignID: campaign, Capacity: req.Capacity, Holiday: holidays.IsHoliday(*date)})
	if err != nil {
		return err
	}
	writeData(c, 201, tripData(t))
	return nil
}

func (s *server) updateTrip(c *gin.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return apperr.ValidationField("id", "Geçersiz tur kimliği.")
	}
	var req struct {
		Price    *int64          `json:"unit_price_kurus"`
		Campaign json.RawMessage `json:"campaign_id"`
		Status   *string         `json:"status"`
		Costs    *struct {
			FuelKurus  *int64 `json:"fuel_kurus"`
			FoodKurus  *int64 `json:"food_kurus"`
			StaffKurus *int64 `json:"staff_kurus"`
			OtherKurus *int64 `json:"other_kurus"`
		} `json:"costs"`
	}
	if err := bindJSON(c, &req); err != nil {
		return err
	}
	patch := store.TripPatch{UnitPriceKurus: req.Price, Status: req.Status, Today: s.clock.Today(), CampaignSet: req.Campaign != nil}
	if req.Price == nil && req.Status == nil && req.Costs == nil && !patch.CampaignSet {
		return apperr.ValidationField("trip", "Güncellenecek alan seçin.")
	}
	fields := apperr.Fields{}
	if req.Price != nil {
		validateTripPrice(fields, req.Price)
	}
	if req.Status != nil && !domain.Contains(domain.TripStatuses, *req.Status) {
		fields.Add("status", "Geçersiz tur durumu.")
	}
	// Alan gönderilmezse kampanya korunur, açıkça null gönderilirse kaldırılır.
	if patch.CampaignSet && string(req.Campaign) != "null" {
		var value string
		if err := json.Unmarshal(req.Campaign, &value); err != nil {
			return apperr.ValidationField("campaign_id", "Geçersiz kampanya kimliği.")
		}
		patch.CampaignID = parseUUIDField(fields, "campaign_id", value, true)
	}
	if req.Costs != nil {
		cost := func(key string, v *int64) int64 {
			if v == nil || *v < 0 || *v > domain.MaxCostKurus {
				fields.Add("costs."+key, "Her gider kalemi için 0 ile 100.000.000 TL arasında bir tutar girin.")
				return 0
			}
			return *v
		}
		patch.Costs = &domain.Costs{
			FuelKurus:  cost("fuel_kurus", req.Costs.FuelKurus),
			FoodKurus:  cost("food_kurus", req.Costs.FoodKurus),
			StaffKurus: cost("staff_kurus", req.Costs.StaffKurus),
			OtherKurus: cost("other_kurus", req.Costs.OtherKurus),
		}
	}
	if err := fields.Err(); err != nil {
		return err
	}
	ctx, op := c.Request.Context(), operator(c)
	if patch.CampaignID != nil {
		trip, err := s.db.TripForOperator(ctx, op, id)
		if err != nil {
			return err
		}
		if err := s.validateTripCampaign(c, *patch.CampaignID, trip.BoatID, trip.TripDate); err != nil {
			return err
		}
	}
	t, err := s.db.UpdateTrip(ctx, op, id, patch)
	if err != nil {
		return err
	}
	writeData(c, 200, tripData(t))
	return nil
}
