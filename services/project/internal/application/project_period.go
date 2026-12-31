package application

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// PeriodCore moves the material of a project, all or nothing.
type PeriodCore interface {
	ExecutePeriod(context.Context, string, rental.PeriodCommand) (*rental.PeriodResult, error)
}

// MaterialShift tells how much material followed the new project times and how
// much stayed because it has a period of its own.
type MaterialShift struct {
	Moved int `json:"moved"`
	Kept  int `json:"kept"`
}

// PeriodConflict is material that is missing at the new project times.
type PeriodConflict struct {
	EquipmentID   uuid.UUID       `json:"equipment_id"`
	EquipmentName string          `json:"equipment_name"`
	Missing       int64           `json:"missing"`
	From          *time.Time      `json:"from"`
	Until         *time.Time      `json:"until"`
	BufferHours   int             `json:"buffer_hours"`
	Bookings      []PeriodBooking `json:"bookings"`
}

type PeriodBooking struct {
	rental.PeriodBooking
	ProjectName string `json:"project_name"`
}

// maxNamedConflicts keeps the message readable; the details hold all of them.
const maxNamedConflicts = 3

// ShiftMaterial takes the material along when the project times change. It runs
// inside the project lock after the project itself was saved, so a conflict or
// an outage also undoes the new times.
func (s *ProjectService) ShiftMaterial(ctx context.Context, auth string, core PeriodCore, before, after *domain.Project) (*MaterialShift, error) {
	command, needed := periodCommand(before, after)
	if !needed {
		return nil, nil
	}
	shifter, ok := s.projectRepo.(domain.ReservationShifter)
	if !ok || core == nil {
		return nil, periodUnavailable()
	}
	result, err := core.ExecutePeriod(ctx, auth, command)
	if err != nil {
		var app *apperrors.AppError
		if stderrors.As(err, &app) && app.HTTPStatus < http.StatusInternalServerError {
			return nil, err
		}
		return nil, periodUnavailable()
	}
	if !result.Accepted {
		return nil, s.periodConflict(ctx, after.TenantID, result.Conflicts)
	}
	if err := shifter.ShiftReservations(ctx, after.ID, after.TenantID, result.Requirements); err != nil {
		return nil, err
	}
	return &MaterialShift{Moved: result.Moved, Kept: result.Kept}, nil
}

func periodUnavailable() error {
	return apperrors.New("RENTAL_UNAVAILABLE", "Die Zeiten wurden nicht gespeichert, weil der Bestand gerade nicht antwortet. Bitte dieselbe Änderung gleich noch einmal speichern.", http.StatusServiceUnavailable)
}

// periodCommand moves what was planned for the whole project (setup included)
// and what was planned for the rental period only. Its ID depends on the state
// before the change: saving again after an interruption repeats the same
// operation, the same change at a later time is a new one.
func periodCommand(before, after *domain.Project) (rental.PeriodCommand, bool) {
	command := rental.PeriodCommand{ProjectID: after.ID}
	oldFrom, oldUntil := before.Occupancy()
	newFrom, newUntil := after.Occupancy()
	oldStart, oldEnd := before.RentalPeriod()
	newStart, newEnd := after.RentalPeriod()
	add := func(from, until, startsAt, endsAt *time.Time) {
		if startsAt == nil || endsAt == nil || sameMoment(from, startsAt) && sameMoment(until, endsAt) {
			return
		}
		command.Moves = append(command.Moves, rental.PeriodMove{From: from, Until: until, StartsAt: *startsAt, EndsAt: *endsAt})
	}
	add(oldFrom, oldUntil, newFrom, newUntil)
	if !sameMoment(oldStart, oldFrom) || !sameMoment(oldEnd, oldUntil) {
		add(oldStart, oldEnd, newStart, newEnd)
	}
	if len(command.Moves) == 0 {
		return command, false
	}
	key := "period:" + before.UpdatedAt.UTC().Format(time.RFC3339Nano)
	for _, at := range []*time.Time{oldFrom, oldUntil, newFrom, newUntil, oldStart, oldEnd, newStart, newEnd} {
		key += "|"
		if at != nil {
			key += at.UTC().Format(time.RFC3339)
		}
	}
	command.OperationID = uuid.NewSHA1(after.ID, []byte(key))
	return command, true
}

func sameMoment(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

func (s *ProjectService) periodConflict(ctx context.Context, tenant uuid.UUID, found []rental.PeriodConflict) error {
	names := map[uuid.UUID]string{}
	conflicts := make([]PeriodConflict, 0, len(found))
	for _, item := range found {
		conflict := PeriodConflict{EquipmentID: item.EquipmentID, EquipmentName: item.EquipmentName, Missing: item.Missing,
			From: item.From, Until: item.Until, BufferHours: item.BufferHours, Bookings: []PeriodBooking{}}
		for _, booking := range item.Bookings {
			name, known := names[booking.ProjectID]
			if !known {
				if project, err := s.projectRepo.GetByID(ctx, booking.ProjectID, tenant); err == nil {
					name = project.Name
				}
				names[booking.ProjectID] = name
			}
			conflict.Bookings = append(conflict.Bookings, PeriodBooking{PeriodBooking: booking, ProjectName: name})
		}
		conflicts = append(conflicts, conflict)
	}
	lines := []string{}
	for i, conflict := range conflicts {
		if i == maxNamedConflicts {
			lines = append(lines, fmt.Sprintf("Weitere betroffene Geräte: %d.", len(conflicts)-i))
			break
		}
		lines = append(lines, conflict.sentence())
	}
	err := apperrors.New("PERIOD_CONFLICT", "Die neuen Zeiten wurden nicht gespeichert, weil Material fehlt. "+strings.Join(lines, " "), http.StatusConflict)
	err.Details = map[string]any{"conflicts": conflicts}
	return err
}

func (c PeriodConflict) sentence() string {
	text := fmt.Sprintf("%s (es fehlen %d)", c.EquipmentName, c.Missing)
	if c.Missing == 1 {
		text = c.EquipmentName + " (es fehlt 1)"
	}
	if len(c.Bookings) == 0 {
		return text + "."
	}
	booking := c.Bookings[0]
	name := "ein anderes Projekt"
	if booking.ProjectName != "" {
		name = "„" + booking.ProjectName + "“"
	}
	text += " ist für " + name + " gebucht"
	switch {
	case booking.Overdue && booking.EndsAt != nil:
		text += ", die Rückgabe war fällig bis " + rental.FormatEnd(*booking.EndsAt)
	case booking.StartsAt != nil && booking.EndsAt != nil:
		text += ": " + rental.FormatPeriod(*booking.StartsAt, *booking.EndsAt)
	}
	if c.BufferHours > 0 {
		text += fmt.Sprintf(", danach %d Stunden Vorbereitung", c.BufferHours)
	}
	if more := len(c.Bookings) - 1; more == 1 {
		text += " und für ein weiteres Projekt"
	} else if more > 1 {
		text += fmt.Sprintf(" und für %d weitere Projekte", more)
	}
	return text + "."
}
