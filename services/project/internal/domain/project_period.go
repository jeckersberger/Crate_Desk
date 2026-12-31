package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

// RentalPeriod is the rented and billed time, [from, until). A side without a
// date is nil; a date without a time counts as a whole day.
func (p *Project) RentalPeriod() (from, until *time.Time) {
	return startMoment(p.StartAt, p.StartDate), endMoment(p.EndAt, p.EndDate)
}

// Occupancy additionally covers setup and dismantling: how long the material is
// away from the warehouse.
func (p *Project) Occupancy() (from, until *time.Time) {
	from, until = p.RentalPeriod()
	if setup := startMoment(p.SetupAt, p.SetupDate); setup != nil && (from == nil || setup.Before(*from)) {
		from = setup
	}
	if teardown := endMoment(p.TeardownAt, p.TeardownDate); teardown != nil && (until == nil || teardown.After(*until)) {
		until = teardown
	}
	return from, until
}

// FillOccupancy updates the two derived fields of the API answer.
func (p *Project) FillOccupancy() { p.OccupiedFrom, p.OccupiedUntil = p.Occupancy() }

func startMoment(at, date *time.Time) *time.Time {
	if at != nil {
		return utc(*at)
	}
	if date != nil {
		return utc(rental.DayStart(*date))
	}
	return nil
}

func endMoment(at, date *time.Time) *time.Time {
	if at != nil {
		return utc(*at)
	}
	if date != nil {
		return utc(rental.DayEnd(*date))
	}
	return nil
}

func utc(at time.Time) *time.Time {
	at = at.UTC()
	return &at
}

// SetPeriod keeps the calendar days in step with the exact times.
func (r *Reservation) SetPeriod(from, until time.Time) {
	r.StartsAt, r.EndsAt = from.UTC(), until.UTC()
	r.StartDate, r.EndDate = rental.Day(from), rental.LastDay(until)
}

// ReservationShifter stores the new times that the rental core confirmed for a
// project. It only works inside the project lock.
type ReservationShifter interface {
	ShiftReservations(ctx context.Context, project, tenant uuid.UUID, moved []rental.Requirement) error
}
