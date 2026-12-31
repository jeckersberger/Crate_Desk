package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTimerCountsBreaks(t *testing.T) {
	start := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	entry := TimeEntry{CheckInTime: start, Status: TimeEntryStatusActive}
	if err := entry.EndBreak(at(1)); !errors.Is(err, ErrNoBreakRunning) {
		t.Fatal(err)
	}
	for _, step := range []error{entry.StartBreak(at(60)), entry.EndBreak(at(75)), entry.StartBreak(at(120))} {
		if step != nil {
			t.Fatal(step)
		}
	}
	if err := entry.StartBreak(at(121)); !errors.Is(err, ErrBreakRunning) {
		t.Fatal(err)
	}
	// Eine noch laufende Pause endet mit dem Stopp.
	if err := entry.Stop(at(150), nil, at(150)); err != nil {
		t.Fatal(err)
	}
	if entry.BreakMinutes != 45 || *entry.DurationMinutes != 105 || entry.BreakStartedAt != nil || entry.Status != TimeEntryStatusCompleted {
		t.Fatalf("%+v", entry)
	}
	if err := entry.Stop(at(160), nil, at(160)); !errors.Is(err, ErrNoActiveCheckIn) {
		t.Fatal(err)
	}
}

func TestTimeEntryLimits(t *testing.T) {
	now := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	end := func(hours int) time.Time { return now.Add(time.Duration(hours) * time.Hour) }
	for name, test := range map[string]struct {
		err  error
		want error
	}{
		"rückwärts":     {(&TimeEntry{}).SetWork(end(-1), end(-2), 0, now), ErrInvalidTimeRange},
		"ohne beginn":   {(&TimeEntry{}).SetWork(time.Time{}, end(-2), 0, now), ErrInvalidTimeRange},
		"zukunft":       {(&TimeEntry{}).SetWork(end(-1), end(1), 0, now), ErrFutureTime},
		"über 24 h":     {(&TimeEntry{}).SetWork(end(-30), end(-1), 0, now), ErrEntryTooLong},
		"nur pause":     {(&TimeEntry{}).SetWork(end(-2), end(-1), 60, now), ErrInvalidBreakMinutes},
		"negative p.":   {(&TimeEntry{}).SetWork(end(-2), end(-1), -1, now), ErrInvalidBreakMinutes},
		"vergessen":     {(&TimeEntry{CheckInTime: end(-40), Status: TimeEntryStatusActive}).Stop(now, nil, now), ErrEntryTooLong},
		"storniert":     {(&TimeEntry{Status: TimeEntryStatusCancelled}).CorrectTimes(end(-2), nil, 0, now), ErrTimeEntryCancelled},
		"doppelt weg":   {(&TimeEntry{Status: TimeEntryStatusCancelled}).Cancel(), ErrTimeEntryCancelled},
		"timer mit end": {(&TimeEntry{Status: TimeEntryStatusActive}).CorrectTimes(end(-2), &now, 0, now), ErrInvalidTimeRange},
		"lange notiz":   {(&TimeEntry{}).Describe("", strings.Repeat("ä", 2001)), ErrInvalidTimeText},
	} {
		if !errors.Is(test.err, test.want) {
			t.Errorf("%s: %v, want %v", name, test.err, test.want)
		}
	}
	if _, err := ValidReason("  "); !errors.Is(err, ErrReasonRequired) {
		t.Error(err)
	}
}

func TestSummarizeTimes(t *testing.T) {
	zone := time.FixedZone("MESZ", 2*3600)
	kim, project, minutes := uuid.New(), uuid.New(), 90
	late := time.Date(2026, 6, 30, 22, 30, 0, 0, time.UTC) // in Deutschland schon der 1. Juli
	summary := SummarizeTimes([]*TimeEntry{
		{CrewMemberID: kim, CrewMemberName: "Kim", ProjectID: &project, Activity: "Aufbau", CheckInTime: late, DurationMinutes: &minutes, BreakMinutes: 10, Status: TimeEntryStatusCompleted},
		{CrewMemberID: kim, CrewMemberName: "Kim", CheckInTime: late, DurationMinutes: &minutes, Status: TimeEntryStatusCompleted},
		{CrewMemberID: kim, DurationMinutes: &minutes, Status: TimeEntryStatusCancelled},
		{CrewMemberID: kim, Status: TimeEntryStatusActive},
	}, zone)
	if summary.Minutes != 180 || summary.BreakMinutes != 10 || summary.Entries != 2 || summary.Running != 1 {
		t.Fatalf("%+v", summary)
	}
	if len(summary.ByMember) != 1 || summary.ByMember[0].Minutes != 180 || len(summary.ByProject) != 2 || len(summary.ByActivity) != 2 {
		t.Fatalf("%+v", summary)
	}
	if len(summary.ByDay) != 1 || summary.ByDay[0].Name != "2026-07-01" {
		t.Fatalf("day: %+v", summary.ByDay[0])
	}
}

func TestAssignmentAnswerAndStatus(t *testing.T) {
	me, now := uuid.New(), time.Now()
	fresh := func() *CrewAssignment { return &CrewAssignment{CrewMemberID: me, Status: AssignmentStatusPlanned} }
	if err := fresh().Answer(uuid.New(), BookingStatusAccepted, "", Actor{}, now); !errors.Is(err, ErrOwnAssignmentsOnly) {
		t.Error(err)
	}
	if err := fresh().Answer(me, "confirmed", "", Actor{}, now); !errors.Is(err, ErrAssignmentAnswer) {
		t.Error(err)
	}
	assignment := fresh()
	if err := assignment.Answer(me, BookingStatusDeclined, " krank ", Actor{ID: me}, now); err != nil || assignment.Status != AssignmentStatusCancelled || assignment.ResponseMessage != "krank" {
		t.Errorf("%v %+v", err, assignment)
	}
	if err := assignment.Answer(me, BookingStatusAccepted, "", Actor{}, now); !errors.Is(err, ErrAssignmentAnswered) {
		t.Error(err)
	}
	if err := assignment.ChangeStatus(AssignmentStatusPlanned); err != nil || assignment.RespondedAt != nil || assignment.ResponseMessage != "" {
		t.Errorf("replanned: %v %+v", err, assignment)
	}
	if err := assignment.ChangeStatus(AssignmentStatusCompleted); !errors.Is(err, ErrAssignmentTransition) {
		t.Error(err)
	}
}
