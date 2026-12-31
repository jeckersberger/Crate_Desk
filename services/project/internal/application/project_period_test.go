package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

func moment(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestWholeDaysAndExactTimes(t *testing.T) {
	p := &domain.Project{}
	if err := applyProjectDates(p, projectTimes{startDate: text("2026-08-01"), endDate: text("2026-08-03")}); err != nil {
		t.Fatal(err)
	}
	from, until := p.Occupancy()
	if !from.Equal(moment(t, "2026-08-01T00:00:00+02:00")) || !until.Equal(moment(t, "2026-08-04T00:00:00+02:00")) || p.StartAt != nil {
		t.Fatalf("whole days: %v %v", from, until)
	}
	// The end is entered at noon, setup starts the evening before.
	if err := applyProjectDates(p, projectTimes{endAt: text("2026-08-03T12:00:30+02:00"), setupAt: text("2026-07-31T18:00:00+02:00")}); err != nil {
		t.Fatal(err)
	}
	start, end := p.RentalPeriod()
	from, until = p.Occupancy()
	if !start.Equal(moment(t, "2026-08-01T00:00:00+02:00")) || !end.Equal(moment(t, "2026-08-03T12:00:00+02:00")) ||
		!from.Equal(moment(t, "2026-07-31T18:00:00+02:00")) || !until.Equal(*end) || p.SetupDate.Format(time.DateOnly) != "2026-07-31" || !p.OccupiedFrom.Equal(*from) {
		t.Fatalf("exact: %v %v %v %v", start, end, from, until)
	}
	// A caller that only knows dates keeps the time of an unchanged date.
	if err := applyProjectDates(p, projectTimes{startDate: text("2026-08-02"), endDate: text("2026-08-03")}); err != nil || p.EndAt == nil || p.StartDate.Day() != 2 {
		t.Fatalf("unchanged date: %v %v", err, p.EndAt)
	}
	// An empty time returns to the whole day, midnight is the whole day.
	if err := applyProjectDates(p, projectTimes{endAt: text("")}); err != nil || p.EndAt != nil || p.EndDate.Day() != 3 {
		t.Fatalf("dropped time: %v %v", err, p.EndDate)
	}
	if err := applyProjectDates(p, projectTimes{endAt: text("2026-08-05T00:00:00+02:00")}); err != nil || p.EndAt != nil || p.EndDate.Day() != 4 {
		t.Fatalf("midnight: %v %v", err, p.EndDate)
	}
	for name, bad := range map[string]projectTimes{
		"no zone": {startAt: text("2026-08-03T12:00")}, "end before start": {startAt: text("2026-08-04T12:00:00+02:00"), endAt: text("2026-08-04T11:59:00+02:00")},
		"empty period": {startAt: text("2026-08-04T12:00:00+02:00"), endAt: text("2026-08-04T12:00:00+02:00")},
	} {
		if err := applyProjectDates(p, bad); !badRequest(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCopyKeepsTheTimeOfDayAcrossTheClockChange(t *testing.T) {
	p := &domain.Project{Name: "Frühjahr"}
	if err := applyProjectDates(p, projectTimes{startAt: text("2026-03-27T14:00:00+01:00"), endAt: text("2026-03-28T12:00:00+01:00")}); err != nil {
		t.Fatal(err)
	}
	copied, days, err := copiedProject(p, CopyProjectRequest{StartDate: "2026-04-03"})
	if err != nil || days != 7 || !copied.StartAt.Equal(moment(t, "2026-04-03T14:00:00+02:00")) || !copied.EndAt.Equal(moment(t, "2026-04-04T12:00:00+02:00")) || copied.EndDate.Format(time.DateOnly) != "2026-04-04" {
		t.Fatalf("%v %v %v %v", copied.StartAt, copied.EndAt, days, err)
	}
	if !p.StartAt.Equal(moment(t, "2026-03-27T14:00:00+01:00")) {
		t.Fatal("original changed")
	}
	item := domain.PlannedMaterial{}
	item.SetPeriod(*copied.StartAt, moment(t, "2026-04-05T00:00:00+02:00"))
	if item.StartsAt != "2026-04-03T12:00:00Z" || item.EndsAt != "" || item.EndDate != "2026-04-04" {
		t.Fatalf("%+v", item)
	}
}

func TestCalendarFileHasTimesOnlyWhereTheProjectHasThem(t *testing.T) {
	timed, plain := &domain.Project{ID: uuid.New(), Name: "Genau"}, &domain.Project{ID: uuid.New(), Name: "Ganztägig"}
	if applyProjectDates(timed, projectTimes{startDate: text("2026-08-01"), endAt: text("2026-08-01T12:30:00+02:00")}) != nil ||
		applyProjectDates(plain, projectTimes{startDate: text("2026-08-01"), endDate: text("2026-08-02")}) != nil {
		t.Fatal("invalid fixture")
	}
	service := NewProjectService(&mockProjectRepo{getByDateRange: func(context.Context, uuid.UUID, time.Time, time.Time) ([]*domain.Project, error) {
		return []*domain.Project{timed, plain}, nil
	}}, nil, nil, zerolog.Nop())
	file, err := service.ExportICS(context.Background(), uuid.New(), "2026-08-01", "2026-08-31")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DTSTART:20260731T220000Z\r\nDTEND:20260801T103000Z\r\nSUMMARY:Genau", "DTSTART;VALUE=DATE:20260801\r\nDTEND;VALUE=DATE:20260803\r\nSUMMARY:Ganztägig"} {
		if !strings.Contains(file, want) {
			t.Errorf("missing %q in %s", want, file)
		}
	}
}

func TestPeriodCommandMovesOccupancyAndRentalPeriod(t *testing.T) {
	before := &domain.Project{ID: uuid.New(), UpdatedAt: moment(t, "2026-01-01T00:00:00Z")}
	if err := applyProjectDates(before, projectTimes{startDate: text("2026-08-01"), endDate: text("2026-08-02"), setupDate: text("2026-07-31")}); err != nil {
		t.Fatal(err)
	}
	same := *before
	if _, needed := periodCommand(before, &same); needed {
		t.Fatal("nothing changed")
	}
	after := *before
	if err := applyProjectDates(&after, projectTimes{endAt: text("2026-08-02T12:00:00+02:00")}); err != nil {
		t.Fatal(err)
	}
	first, needed := periodCommand(before, &after)
	if !needed || len(first.Moves) != 2 || !first.Moves[0].From.Equal(rental.DayStart(*before.SetupDate)) || !first.Moves[1].From.Equal(rental.DayStart(*before.StartDate)) || !first.Moves[1].EndsAt.Equal(*after.EndAt) {
		t.Fatalf("%+v", first)
	}
	if again, _ := periodCommand(before, &after); again.OperationID != first.OperationID {
		t.Fatal("a repeated save must be the same operation")
	}
	before.UpdatedAt = before.UpdatedAt.Add(time.Second)
	if later, _ := periodCommand(before, &after); later.OperationID == first.OperationID {
		t.Fatal("a later change must be a new operation")
	}
	empty := domain.Project{ID: before.ID}
	if _, needed := periodCommand(before, &empty); needed {
		t.Fatal("material cannot move to unknown times")
	}
}
