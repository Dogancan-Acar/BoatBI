// Package domain, katmanlar arasında paylaşılan veri tiplerini ve iş kurallarını içerir.
package domain

import (
	"time"

	"github.com/google/uuid"

	"tekneturu/backend/internal/dates"
)

// Sabit değer kümeleri (DB CHECK kısıtlarıyla aynı).
const (
	TripScheduled = "scheduled"
	TripCompleted = "completed"
	TripCancelled = "cancelled"

	ResConfirmed = "confirmed"
	ResCancelled = "cancelled"
	ResCompleted = "completed"
	ResNoShow    = "no_show"

	SourceQR         = "qr"
	SourcePhone      = "phone"
	SourceWalkIn     = "walk_in"
	SourceHistorical = "historical"

	OriginSynthetic = "synthetic"
	OriginReal      = "real"
	OriginApp       = "app"
)

var (
	TripStatuses     = []string{TripScheduled, TripCompleted, TripCancelled}
	ResStatuses      = []string{ResConfirmed, ResCancelled, ResCompleted, ResNoShow}
	CampaignKinds    = []string{"weekday_discount", "early_booking", "group", "other"}
	WeatherOrder     = []string{"sunny", "partly_cloudy", "cloudy", "windy", "rainy"}
	MaxPassengers    = 20
	MinBoatCapacity  = 1
	MaxBoatCapacity  = 500
	MaxUnitPriceKrs  = int64(100_000_000) // 1.000.000 TL üst sınır (yazım hatalarına karşı)
	MaxCostKurus     = int64(10_000_000_000)
	ReservationRefPx = "DEMO-"
)

func Contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

type Operator struct {
	ID   uuid.UUID
	Name string
}

type Boat struct {
	ID           uuid.UUID
	OperatorID   uuid.UUID
	OperatorName string
	Name         string
	Slug         string
	Capacity     int
	IsActive     bool
	CreatedAt    time.Time
}

func (b Boat) BookingPath() string { return "/book/" + b.Slug }

type Campaign struct {
	ID              uuid.UUID
	BoatID          uuid.UUID
	Name            string
	Kind            string
	DiscountPercent int
	StartDate       time.Time
	EndDate         time.Time
}

type Costs struct {
	FuelKurus  int64
	FoodKurus  int64
	StaffKurus int64
	OtherKurus int64
}

func (c Costs) Total() int64 { return c.FuelKurus + c.FoodKurus + c.StaffKurus + c.OtherKurus }

// FixedTotal, yolcu sayısından bağımsız kabul edilen giderler (yakıt, personel, diğer).
func (c Costs) FixedTotal() int64 { return c.FuelKurus + c.StaffKurus + c.OtherKurus }

// Trip, tur kaydı ve rezervasyonlardan türetilen toplamları içerir.
type Trip struct {
	ID              uuid.UUID
	BoatID          uuid.UUID
	BoatName        string
	TripDate        time.Time
	Status          string
	Capacity        int
	UnitPriceKurus  int64
	CampaignID      *uuid.UUID
	CampaignName    *string
	CampaignKind    *string
	CampaignPercent *int
	WeatherCategory *string
	TemperatureC    *int
	WindKmh         *int
	Holiday         bool
	DataOrigin      string
	Costs           *Costs
	CreatedAt       time.Time

	// İptal edilmemiş rezervasyonlardan türetilir.
	ReservedPassengers   int
	BookedAmountKurus    int64
	ActiveReservations   int
	AttendanceKnownCount int // attended_count girilmiş aktif rezervasyon sayısı
	AttendedSum          int
	AttendedRevenueKurus int64
}

func (t Trip) DayType() string { return dates.DayType(t.TripDate) }

func (t Trip) Remaining() int {
	if r := t.Capacity - t.ReservedPassengers; r > 0 {
		return r
	}
	return 0
}

// AttendanceComplete, tüm aktif rezervasyonların katılımı girilmişse true.
// Rezervasyonu olmayan tamamlanmış tur 0 katılımla tamdır.
func (t Trip) AttendanceComplete() bool {
	if t.ActiveReservations == 0 {
		return t.Status == TripCompleted
	}
	return t.AttendanceKnownCount == t.ActiveReservations
}

// AttendedPassengers, katılım bilinmiyorsa nil döner (0 kabul edilmez).
func (t Trip) AttendedPassengers() *int {
	if !t.AttendanceComplete() {
		return nil
	}
	v := t.AttendedSum
	return &v
}

// RealizedRevenue = katılan yolcu × kayıtlı birim fiyat; katılım eksikse nil.
func (t Trip) RealizedRevenue() *int64 {
	if !t.AttendanceComplete() {
		return nil
	}
	v := t.AttendedRevenueKurus
	return &v
}

// Profit = gerçekleşen gelir − toplam gider; biri eksikse nil.
func (t Trip) Profit() *int64 {
	rev := t.RealizedRevenue()
	if rev == nil || t.Costs == nil {
		return nil
	}
	v := *rev - t.Costs.Total()
	return &v
}

type Reservation struct {
	ID             uuid.UUID
	Reference      string
	TripID         uuid.UUID
	TripDate       time.Time
	BoatID         uuid.UUID
	BoatName       string
	CreatedAt      time.Time
	PassengerCount int
	UnitPriceKurus int64
	CampaignID     *uuid.UUID
	Source         string
	Status         string
	AttendedCount  *int
}

func (r Reservation) TotalKurus() int64 { return int64(r.PassengerCount) * r.UnitPriceKurus }

func IsActiveReservation(status string) bool { return status != ResCancelled }
