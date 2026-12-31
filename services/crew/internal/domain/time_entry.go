package domain

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Status eines Zeiteintrags.
const (
	TimeEntryStatusActive    = "active"
	TimeEntryStatusCompleted = "completed"
	TimeEntryStatusCancelled = "cancelled"
)

// Einträge im Protokoll der Zeiterfassung.
const (
	TimeActionStarted      = "started"
	TimeActionBreakStarted = "break_started"
	TimeActionBreakEnded   = "break_ended"
	TimeActionStopped      = "stopped"
	TimeActionAdded        = "added"
	TimeActionCorrected    = "corrected"
	TimeActionCancelled    = "cancelled"
)

const (
	maxEntryDuration = 24 * time.Hour
	// Uhren von Browser und Server dürfen leicht voneinander abweichen.
	clockSkew = 2 * time.Minute
)

var (
	ErrTimeEntryNotFound   = missing("Der Zeiteintrag wurde nicht gefunden.")
	ErrAlreadyCheckedIn    = conflict("Für diese Person läuft bereits eine Zeiterfassung.")
	ErrNoActiveCheckIn     = conflict("Für diese Person läuft keine Zeiterfassung.")
	ErrBreakRunning        = conflict("Die Pause läuft bereits.")
	ErrNoBreakRunning      = conflict("Es läuft keine Pause.")
	ErrTimeEntryCancelled  = conflict("Ein stornierter Zeiteintrag kann nicht mehr geändert werden.")
	ErrTimeOverlap         = conflict("In diesem Zeitraum gibt es für diese Person bereits einen Zeiteintrag.")
	ErrOwnTimesOnly        = apperrors.Wrap(apperrors.ErrForbidden, "Nur die eigene Arbeitszeit ist für dieses Benutzerkonto sichtbar.")
	ErrInvalidTimeRange    = invalid("Das Ende muss nach dem Beginn liegen.")
	ErrFutureTime          = invalid("Arbeitszeit kann nicht in der Zukunft liegen.")
	ErrEntryTooLong        = invalid("Ein Zeiteintrag darf höchstens 24 Stunden lang sein. Bitte Beginn und tatsächliches Ende angeben.")
	ErrInvalidBreakMinutes = invalid("Die Pause muss kürzer als der Zeitraum sein.")
	ErrInvalidTimeText     = invalid("Tätigkeit (höchstens 100 Zeichen) oder Notiz (höchstens 2000 Zeichen) ist ungültig.")
	ErrReasonRequired      = invalid("Bitte einen Grund angeben (höchstens 500 Zeichen).")
	ErrAssignmentMismatch  = invalid("Der Einsatz gehört nicht zu dieser Person oder diesem Projekt.")
	ErrTimeProjectNotFound = invalid("Das Projekt wurde nicht gefunden.")
	ErrProjectsUnavailable = apperrors.New("PROJECT_UNAVAILABLE", "Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
)

// TimeEntry ist eine laufende oder abgeschlossene Arbeitszeit einer Person.
type TimeEntry struct {
	ID              uuid.UUID  `json:"id"`
	TenantID        uuid.UUID  `json:"tenant_id"`
	CrewMemberID    uuid.UUID  `json:"crew_member_id"`
	CrewMemberName  string     `json:"crew_member_name"`
	AssignmentID    *uuid.UUID `json:"assignment_id,omitempty"`
	ProjectID       *uuid.UUID `json:"project_id,omitempty"`
	Activity        string     `json:"activity"`
	CheckInTime     time.Time  `json:"check_in_time"`
	CheckOutTime    *time.Time `json:"check_out_time,omitempty"`
	DurationMinutes *int       `json:"duration_minutes,omitempty"`
	BreakMinutes    int        `json:"break_minutes"`
	// BreakSeconds summiert beendete Pausen genau; BreakMinutes ist der volle Minutenwert davon.
	BreakSeconds   int        `json:"break_seconds"`
	BreakStartedAt *time.Time `json:"break_started_at,omitempty"`
	Notes          string     `json:"notes"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// TimeEntryValues sind die Angaben, die das Protokoll vor und nach einer Änderung festhält.
type TimeEntryValues struct {
	AssignmentID *uuid.UUID `json:"assignment_id"`
	ProjectID    *uuid.UUID `json:"project_id"`
	Activity     string     `json:"activity"`
	CheckInTime  time.Time  `json:"check_in_time"`
	CheckOutTime *time.Time `json:"check_out_time"`
	BreakMinutes int        `json:"break_minutes"`
	Notes        string     `json:"notes"`
	Status       string     `json:"status"`
}

// TimeEntryEvent ist ein unveränderlicher Protokolleintrag.
type TimeEntryEvent struct {
	ID         int64            `json:"id"`
	Action     string           `json:"action"`
	Reason     string           `json:"reason"`
	Old        *TimeEntryValues `json:"old"`
	New        *TimeEntryValues `json:"new"`
	ActorID    *uuid.UUID       `json:"actor_id"`
	ActorEmail string           `json:"actor_email"`
	CreatedAt  time.Time        `json:"created_at"`
}

// TimeEntryChange beschreibt, wer einen Eintrag warum ändert.
type TimeEntryChange struct {
	Action string
	Reason string
	Actor  Actor
}

// TimeEntryFilter schränkt Listen ein; From gilt einschließlich, To ausschließlich.
type TimeEntryFilter struct {
	MemberID  *uuid.UUID
	ProjectID *uuid.UUID
	From, To  *time.Time
}

// TimeEntryRepository speichert jede Änderung zusammen mit ihrem Protokolleintrag.
type TimeEntryRepository interface {
	// Add legt einen Eintrag an, wenn er sich mit keinem anderen der Person überschneidet.
	Add(ctx context.Context, entry *TimeEntry, change TimeEntryChange) error
	// Modify sperrt den Eintrag, wendet apply an und prüft erneut auf Überschneidungen.
	Modify(ctx context.Context, tenantID, id uuid.UUID, change TimeEntryChange, apply func(*TimeEntry) error) (*TimeEntry, error)
	GetByID(ctx context.Context, tenantID, id uuid.UUID) (*TimeEntry, error)
	GetActiveByMember(ctx context.Context, crewMemberID, tenantID uuid.UUID) (*TimeEntry, error)
	List(ctx context.Context, tenantID uuid.UUID, filter TimeEntryFilter) ([]*TimeEntry, error)
	ListEvents(ctx context.Context, tenantID, id uuid.UUID) ([]*TimeEntryEvent, error)
}

// ProjectDirectory kennt die Projekte, die der Aufrufer sehen darf.
type ProjectDirectory interface {
	// Name liefert ErrTimeProjectNotFound, wenn es das Projekt im Mandanten nicht gibt.
	Name(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error)
}

// Values liefert die protokollierten Angaben.
func (e *TimeEntry) Values() *TimeEntryValues {
	return &TimeEntryValues{
		AssignmentID: e.AssignmentID, ProjectID: e.ProjectID, Activity: e.Activity, CheckInTime: e.CheckInTime,
		CheckOutTime: e.CheckOutTime, BreakMinutes: e.BreakMinutes, Notes: e.Notes, Status: e.Status,
	}
}

func validTimeText(value string, max int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= max && !strings.ContainsRune(value, '\x00')
}

// Describe setzt Tätigkeit und Notiz.
func (e *TimeEntry) Describe(activity, notes string) error {
	activity, notes = strings.TrimSpace(activity), strings.TrimSpace(notes)
	if !validTimeText(activity, 100) || !validTimeText(notes, 2000) {
		return ErrInvalidTimeText
	}
	e.Activity, e.Notes = activity, notes
	return nil
}

// ValidReason prüft die Begründung einer Korrektur oder Stornierung.
func ValidReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || !validTimeText(reason, 500) {
		return "", ErrReasonRequired
	}
	return reason, nil
}

func (e *TimeEntry) setBreak(seconds int) {
	e.BreakSeconds, e.BreakMinutes, e.BreakStartedAt = seconds, seconds/60, nil
}

// StartBreak beginnt eine Pause.
func (e *TimeEntry) StartBreak(now time.Time) error {
	if e.Status != TimeEntryStatusActive {
		return ErrNoActiveCheckIn
	}
	if e.BreakStartedAt != nil {
		return ErrBreakRunning
	}
	e.BreakStartedAt = &now
	return nil
}

// EndBreak beendet die laufende Pause und zählt sie zur Pausenzeit.
func (e *TimeEntry) EndBreak(now time.Time) error {
	if e.Status != TimeEntryStatusActive {
		return ErrNoActiveCheckIn
	}
	if e.BreakStartedAt == nil {
		return ErrNoBreakRunning
	}
	e.setBreak(e.BreakSeconds + max(0, int(now.Sub(*e.BreakStartedAt).Seconds())))
	return nil
}

// complete setzt Zeitraum und Dauer eines abgeschlossenen Eintrags.
func (e *TimeEntry) complete(start, end time.Time, breakSeconds int, now time.Time) error {
	switch {
	case end.Before(start):
		return ErrInvalidTimeRange
	case end.After(now.Add(clockSkew)):
		return ErrFutureTime
	case end.Sub(start) > maxEntryDuration:
		return ErrEntryTooLong
	}
	net := int(end.Sub(start).Minutes()) - breakSeconds/60
	if breakSeconds < 0 || net < 0 {
		return ErrInvalidBreakMinutes
	}
	e.setBreak(breakSeconds)
	e.CheckInTime, e.CheckOutTime, e.DurationMinutes, e.Status = start, &end, &net, TimeEntryStatusCompleted
	return nil
}

// Stop beendet die laufende Zeiterfassung. Ohne breakMinutes zählen die erfassten Pausen.
func (e *TimeEntry) Stop(end time.Time, breakMinutes *int, now time.Time) error {
	if e.Status != TimeEntryStatusActive {
		return ErrNoActiveCheckIn
	}
	seconds := e.BreakSeconds
	if e.BreakStartedAt != nil && end.After(*e.BreakStartedAt) {
		seconds += int(end.Sub(*e.BreakStartedAt).Seconds())
	}
	if breakMinutes != nil {
		seconds = *breakMinutes * 60
	}
	return e.complete(e.CheckInTime, end, seconds, now)
}

// SetWork trägt eine abgeschlossene Arbeitszeit ein.
func (e *TimeEntry) SetWork(start, end time.Time, breakMinutes int, now time.Time) error {
	if start.IsZero() || !end.After(start) {
		return ErrInvalidTimeRange
	}
	if breakMinutes < 0 || breakMinutes > 0 && breakMinutes >= int(end.Sub(start).Minutes()) {
		return ErrInvalidBreakMinutes
	}
	return e.complete(start, end, breakMinutes*60, now)
}

// CorrectTimes ändert die Zeiten. Ein laufender Eintrag behält sein offenes Ende.
func (e *TimeEntry) CorrectTimes(start time.Time, end *time.Time, breakMinutes int, now time.Time) error {
	if e.Status == TimeEntryStatusCancelled {
		return ErrTimeEntryCancelled
	}
	if e.Status == TimeEntryStatusCompleted {
		if end == nil {
			return ErrInvalidTimeRange
		}
		return e.SetWork(start, *end, breakMinutes, now)
	}
	switch {
	case end != nil || start.IsZero() || e.BreakStartedAt != nil && start.After(*e.BreakStartedAt):
		return ErrInvalidTimeRange
	case start.After(now):
		return ErrFutureTime
	case breakMinutes < 0 || breakMinutes > int(now.Sub(start).Minutes()):
		return ErrInvalidBreakMinutes
	}
	e.CheckInTime = start
	if breakMinutes != e.BreakMinutes {
		e.BreakSeconds, e.BreakMinutes = breakMinutes*60, breakMinutes
	}
	return nil
}

// Cancel storniert den Eintrag; er bleibt sichtbar, zählt aber nicht mehr.
func (e *TimeEntry) Cancel() error {
	if e.Status == TimeEntryStatusCancelled {
		return ErrTimeEntryCancelled
	}
	e.Status, e.BreakStartedAt = TimeEntryStatusCancelled, nil
	return nil
}
