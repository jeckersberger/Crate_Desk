package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Vermerke für die eingeteilte Person.
const (
	NoticeNew     = "new"
	NoticeChanged = "changed"
)

// AssignmentNotice ist ein Einsatz, über den eine Person mit Benutzerkonto zu
// informieren ist.
type AssignmentNotice struct {
	AssignmentID uuid.UUID
	TenantID     uuid.UUID
	UserID       uuid.UUID
	Notice       string
	Status       string
	ProjectName  string
	Role         string
	StartDate    string
	EndDate      string
	StartsAt     *time.Time
	EndsAt       *time.Time
	Place        string
	At           time.Time
}

// NoticeRepository liefert die Hinweise aller Firmen.
type NoticeRepository interface {
	// OpenNotices verwirft überholte Vermerke und liefert die übrigen.
	OpenNotices(ctx context.Context, day string) ([]AssignmentNotice, error)
	// NoticeSent löscht den Vermerk, außer der Einsatz hat sich inzwischen wieder geändert.
	NoticeSent(ctx context.Context, notice AssignmentNotice) error
	// Starting liefert die Einsätze, die am Tag nach day beginnen, sortiert nach Person.
	Starting(ctx context.Context, day string) ([]AssignmentNotice, error)
}

// noteChange merkt einen Hinweis vor. Weiß die Person noch nichts vom Einsatz, bleibt er neu.
func (a *CrewAssignment) noteChange() {
	if a.Notice != NoticeNew {
		a.Notice = NoticeChanged
	}
}
