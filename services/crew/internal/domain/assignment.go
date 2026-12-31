package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
)

// AssignmentFilter schränkt Einsätze ein. From und To sind Kalendertage und
// wählen alle Einsätze, die den Zeitraum berühren.
type AssignmentFilter struct {
	ProjectID *uuid.UUID
	MemberID  *uuid.UUID
	From, To  string
}

// Erlaubte Statuswechsel durch die Disposition. Ein abgesagter Einsatz kann neu geplant werden.
var assignmentTransitions = map[string][]string{
	AssignmentStatusPlanned:   {AssignmentStatusConfirmed, AssignmentStatusCancelled},
	AssignmentStatusConfirmed: {AssignmentStatusActive, AssignmentStatusCompleted, AssignmentStatusCancelled},
	AssignmentStatusActive:    {AssignmentStatusCompleted, AssignmentStatusCancelled},
	AssignmentStatusCancelled: {AssignmentStatusPlanned},
}

// Gründe, warum eine Person nicht frei ist.
const (
	BusyAssigned = "assigned"
	BusyAbsent   = "absent"
)

// SetTimes legt den genauen Zeitraum und die berührten Kalendertage fest.
func (a *CrewAssignment) SetTimes(from, until time.Time, place string) error {
	from, until, place = from.UTC().Truncate(time.Minute), until.UTC().Truncate(time.Minute), strings.TrimSpace(place)
	if from.Year() < 2000 || until.Year() > 2200 || !until.After(from) || until.Sub(from) > 366*24*time.Hour {
		return ErrAssignmentTimes
	}
	if !validTimeText(place, 300) {
		return ErrInvalidAssignment
	}
	a.StartsAt, a.EndsAt, a.Place = &from, &until, place
	a.StartDate = from.In(notify.Berlin).Format(time.DateOnly)
	a.EndDate = until.Add(-time.Minute).In(notify.Berlin).Format(time.DateOnly)
	return nil
}

// Move verlegt einen Einsatz. Die Person muss danach neu zusagen.
func (a *CrewAssignment) Move(from, until time.Time, place string) error {
	if a.StartsAt == nil || a.Status != AssignmentStatusPlanned && a.Status != AssignmentStatusConfirmed {
		return ErrAssignmentTransition
	}
	before := *a
	if err := a.SetTimes(from, until, place); err != nil {
		return err
	}
	if before.StartsAt.Equal(*a.StartsAt) && before.EndsAt.Equal(*a.EndsAt) && before.Place == a.Place {
		return nil
	}
	a.Status, a.RespondedAt, a.RespondedBy, a.ResponseMessage = AssignmentStatusPlanned, nil, nil, ""
	a.noteChange()
	return nil
}

// ChangeStatus setzt einen Status durch die Disposition.
func (a *CrewAssignment) ChangeStatus(target string) error {
	if !slices.Contains(assignmentTransitions[a.Status], target) {
		return ErrAssignmentTransition
	}
	a.Status = target
	if target == AssignmentStatusPlanned || target == AssignmentStatusConfirmed || target == AssignmentStatusCancelled {
		a.noteChange()
	}
	if target == AssignmentStatusPlanned {
		a.RespondedAt, a.RespondedBy, a.ResponseMessage = nil, nil, ""
	}
	return nil
}

// Answer hält die Antwort der eingeteilten Person fest.
func (a *CrewAssignment) Answer(memberID uuid.UUID, answer, message string, actor Actor, now time.Time) error {
	if a.CrewMemberID != memberID {
		return ErrOwnAssignmentsOnly
	}
	message = strings.TrimSpace(message)
	if answer != BookingStatusAccepted && answer != BookingStatusDeclined || !validTimeText(message, 2000) {
		return ErrAssignmentAnswer
	}
	if a.Status != AssignmentStatusPlanned {
		return ErrAssignmentAnswered
	}
	a.Status = AssignmentStatusConfirmed
	if answer == BookingStatusDeclined {
		a.Status = AssignmentStatusCancelled
	}
	a.RespondedAt, a.RespondedBy, a.ResponseMessage = &now, &actor.ID, message
	a.Notice = "" // Wer selbst antwortet, weiß Bescheid.
	return nil
}
