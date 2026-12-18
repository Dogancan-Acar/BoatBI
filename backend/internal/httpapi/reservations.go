package httpapi

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"tekneturu/backend/internal/apperr"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
	"tekneturu/backend/internal/store"
)

func bookingRow(r domain.Reservation) gin.H {
	return gin.H{"id": r.ID, "reference": r.Reference, "trip_id": r.TripID,
		"trip_date": dates.Format(r.TripDate), "boat_id": r.BoatID, "boat_name": r.BoatName,
		"created_at": r.CreatedAt.UTC(), "passenger_count": r.PassengerCount, "unit_price_kurus": r.UnitPriceKurus,
		"total_price_kurus": r.TotalKurus(), "source": r.Source, "status": r.Status, "attended_count": r.AttendedCount}
}

func (s *server) listReservations(c *gin.Context) error {
	f := store.ReservationFilter{OperatorID: operator(c), Status: c.Query("status")}
	var err error
	if f.Status != "" && !domain.Contains(domain.ResStatuses, f.Status) {
		return apperr.ValidationField("status", "Geçersiz rezervasyon durumu.")
	}
	if f.BoatID, err = queryUUID(c, "boat_id"); err != nil {
		return err
	}
	if f.TripID, err = queryUUID(c, "trip_id"); err != nil {
		return err
	}
	if f.From, err = queryDate(c, "from"); err != nil {
		return err
	}
	if f.To, err = queryDate(c, "to"); err != nil {
		return err
	}
	if f.From != nil && f.To != nil && f.From.After(*f.To) {
		return apperr.ValidationField("to", "Tarih aralığı geçersiz.")
	}
	f.Limit, err = strconv.Atoi(c.DefaultQuery("limit", "100"))
	if err != nil || f.Limit < 1 || f.Limit > 500 {
		return apperr.ValidationField("limit", "Sayfa boyutu 1-500 arasında olmalı.")
	}
	f.Offset, err = strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || f.Offset < 0 {
		return apperr.ValidationField("offset", "Başlangıç kaydı geçersiz.")
	}
	rows, n, err := s.db.ListReservations(c.Request.Context(), f)
	if err != nil {
		return err
	}
	list := make([]gin.H, len(rows))
	for i, r := range rows {
		list[i] = bookingRow(r)
	}
	writeList(c, list, meta{Total: n, Limit: f.Limit, Offset: f.Offset})
	return nil
}

func (s *server) publicReservation(c *gin.Context) error {
	if !s.bookings.Allow(c.ClientIP()) {
		return apperr.RateLimited()
	}
	var in struct {
		TripID string `json:"trip_id"`
		Count  int    `json:"passenger_count"`
		Price  *int64 `json:"quoted_unit_price_kurus"`
	}
	if err := bindJSON(c, &in); err != nil {
		return err
	}
	if in.Price == nil || *in.Price < 0 {
		return apperr.ValidationField("quoted_unit_price_kurus", "Gösterilen fiyat gerekli.")
	}
	r, err := s.reserve(c, in.TripID, in.Count, domain.SourceQR, nil, in.Price)
	if err != nil {
		return err
	}
	writeData(c, 201, gin.H{"reservation_id": r.ID, "reference": r.Reference, "boat_name": r.BoatName,
		"trip_date": dates.Format(r.TripDate), "passenger_count": r.PassengerCount, "unit_price_kurus": r.UnitPriceKurus,
		"total_price_kurus": r.TotalKurus(), "status": r.Status, "payment_collected": false})
	return nil
}

func (s *server) manualReservation(c *gin.Context) error {
	var in struct {
		TripID string `json:"trip_id"`
		Count  int    `json:"passenger_count"`
		Source string `json:"source"`
	}
	if err := bindJSON(c, &in); err != nil {
		return err
	}
	if in.Source != domain.SourcePhone && in.Source != domain.SourceWalkIn {
		return apperr.ValidationField("source", "Telefon veya iskele seçin.")
	}
	op := operator(c)
	r, err := s.reserve(c, in.TripID, in.Count, in.Source, &op, nil)
	if err != nil {
		return err
	}
	writeData(c, 201, bookingRow(r))
	return nil
}
func (s *server) reserve(c *gin.Context, trip string, count int, source string, op *uuid.UUID, price *int64) (domain.Reservation, error) {
	id, err := uuid.Parse(trip)
	if err != nil {
		return domain.Reservation{}, apperr.ValidationField("trip_id", "Geçerli bir tur seçin.")
	}
	if count < 1 || count > domain.MaxPassengers {
		return domain.Reservation{}, apperr.ValidationField("passenger_count", "Kişi sayısı 1-20 arasında olmalı.")
	}
	return s.db.CreateReservation(c.Request.Context(), store.CreateReservationInput{TripID: id, PassengerCount: count, Source: source, QuotedUnitPrice: price, OperatorID: op, Today: s.clock.Today()})
}

func (s *server) updateReservation(c *gin.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return apperr.NotFound("")
	}
	var patch struct {
		Status *string `json:"status"`
		Count  *int    `json:"attended_count"`
	}
	if err := bindJSON(c, &patch); err != nil {
		return err
	}
	if (patch.Status == nil) == (patch.Count == nil) {
		return apperr.ValidationField("status", "İptal veya katılım bilgilerinden yalnız birini gönderin.")
	}
	if patch.Status != nil && *patch.Status != domain.ResCancelled {
		return apperr.ValidationField("status", "Durum yalnız iptal için kullanılabilir.")
	}
	r, err := s.db.UpdateReservation(c.Request.Context(), operator(c), id, store.ReservationPatch{Status: patch.Status, AttendedCount: patch.Count, Today: s.clock.Today()})
	if err != nil {
		return err
	}
	writeData(c, 200, bookingRow(r))
	return nil
}
