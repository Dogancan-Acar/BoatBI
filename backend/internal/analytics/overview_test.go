package analytics

import (
	"testing"
	"time"

	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/domain"
)

func TestOverviewIncompleteTrips(t *testing.T) {
	day := dates.Date(2026, time.June, 1)
	first := domain.Trip{
		TripDate: day, Status: domain.TripCompleted, Capacity: 10, UnitPriceKurus: 10000,
		ActiveReservations: 1, AttendanceKnownCount: 1, AttendedSum: 5, AttendedRevenueKurus: 45000,
		Costs: &domain.Costs{FuelKurus: 8000},
	}
	second := first
	second.TripDate = dates.AddDays(day, 1)
	second.Capacity = 30
	second.Costs = &domain.Costs{}
	second.AttendedSum = 0
	second.AttendedRevenueKurus = 0
	overview := func(trip domain.Trip) Overview {
		return BuildOverview(OverviewInput{
			From: day, To: trip.TripDate, Today: dates.AddDays(day, 2), Trips: []domain.Trip{first, trip},
		})
	}
	t.Run("known zero and historical price", func(t *testing.T) {
		c := overview(second).Completed
		if c.TripsMissingAttendance != 0 || c.TripsMissingCosts != 0 || *c.AttendedPassengers != 5 || *c.RealizedOccupancyPct != 12.5 || *c.RevenueKurus != 45000 || *c.CostKurus != 8000 || *c.ProfitKurus != 37000 {
			t.Fatalf("unexpected weighted totals: %+v", c)
		}
	})
	t.Run("missing attendance", func(t *testing.T) {
		trip := second
		trip.AttendanceKnownCount = 0
		ov := overview(trip)
		c := ov.Completed
		if c.TripsMissingAttendance != 1 || c.TripsMissingCosts != 0 || c.AttendedPassengers != nil || c.RealizedOccupancyPct != nil || c.RevenueKurus != nil || c.ProfitKurus != nil || *c.CostKurus != 8000 {
			t.Fatalf("invalid totals with missing attendance: %+v", c)
		}
		if ov.Monthly[0].Passengers != nil || ov.Monthly[0].OccupancyPct != nil || ov.Monthly[0].RevenueKurus != nil || ov.Monthly[0].ProfitKurus != nil || ov.DayTypes[0].RevenueKurus != nil || ov.Campaigns[0].AvgProfitKurus != nil || ov.PriceBands[0].AvgRevenueKurus != nil {
			t.Error("partial attendance was reported as complete")
		}
	})
	t.Run("missing costs", func(t *testing.T) {
		trip := second
		trip.Costs = nil
		ov := overview(trip)
		c := ov.Completed
		if c.TripsMissingAttendance != 0 || c.TripsMissingCosts != 1 || *c.RevenueKurus != 45000 || *c.RealizedOccupancyPct != 12.5 || c.CostKurus != nil || c.ProfitKurus != nil {
			t.Fatalf("invalid totals with missing costs: %+v", c)
		}
		if ov.Monthly[0].CostKurus != nil || ov.Monthly[0].ProfitKurus != nil || ov.DayTypes[0].ProfitKurus != nil || ov.Campaigns[0].AvgProfitKurus != nil {
			t.Error("partial costs were reported as complete")
		}
	})
}
