package domain

import (
	"time"

	"github.com/google/uuid"
)

// MaintenanceSchedule ist ein zeitbasierter Wartungsplan für ein Gerät.
type MaintenanceSchedule struct {
	ID              uuid.UUID  `json:"id"`
	TenantID        uuid.UUID  `json:"tenant_id"`
	EquipmentID     uuid.UUID  `json:"equipment_id"`
	Name            string     `json:"name"`
	IntervalDays    int        `json:"interval_days"`
	LastPerformedAt *time.Time `json:"last_performed_at,omitempty"`
	NextDueAt       string     `json:"next_due_at,omitempty"` // Kalendertag JJJJ-MM-TT
	IsActive        bool       `json:"is_active"`
	Notes           string     `json:"notes,omitempty"`
	Checklist       []string   `json:"checklist"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type ScheduleFilter struct {
	Page        int
	PerPage     int
	EquipmentID *uuid.UUID
	Active      *bool
}

// Validate bereinigt und prüft alle frei eingebbaren Felder.
func (s *MaintenanceSchedule) Validate() error {
	var err error
	if s.EquipmentID == uuid.Nil {
		return ErrEquipmentRequired
	}
	if s.Name, err = cleanName(s.Name, ErrNameRequired); err != nil {
		return err
	}
	if s.IntervalDays < 1 || s.IntervalDays > 3650 {
		return ErrInvalidInterval
	}
	if s.NextDueAt != "" {
		if s.NextDueAt, err = CleanDate(s.NextDueAt); err != nil {
			return err
		}
	} else if s.IsActive {
		return ErrDueDateRequired
	}
	s.Checklist, err = CleanSteps(s.Checklist)
	return err
}

// ScheduleFirstDue setzt die erste Fälligkeit, wenn keine angegeben wurde.
func (s *MaintenanceSchedule) ScheduleFirstDue(today time.Time) {
	if s.NextDueAt == "" {
		s.NextDueAt = addDays(today.Format(dateLayout), s.IntervalDays)
	}
}

// RecordPerformed schreibt den Plan nach erledigter Wartung fort. today ist der
// Kalendertag am Betriebsort, performedAt der genaue Zeitpunkt.
func (s *MaintenanceSchedule) RecordPerformed(performedAt, today time.Time) {
	s.LastPerformedAt = &performedAt
	s.NextDueAt = addDays(today.Format(dateLayout), s.IntervalDays)
}

// SkipOccurrence lässt eine abgebrochene Fälligkeit aus, ohne eine Wartung
// zu behaupten. Bereits überholte Termine werden nicht verändert.
func (s *MaintenanceSchedule) SkipOccurrence(dueOn string, today time.Time) bool {
	if dueOn == "" || dueOn != s.NextDueAt {
		return false
	}
	current := today.Format(dateLayout)
	s.NextDueAt = addDays(dueOn, s.IntervalDays)
	if s.NextDueAt <= current {
		s.NextDueAt = addDays(current, s.IntervalDays)
	}
	return true
}
