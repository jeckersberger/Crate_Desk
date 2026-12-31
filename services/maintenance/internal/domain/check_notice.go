package domain

import (
	"context"

	"github.com/google/uuid"
)

// ChecksDue zählt die anstehenden Prüfungen einer Firma.
type ChecksDue struct {
	TenantID uuid.UUID
	// ECheck ist die gesetzliche Prüfung elektrischer Geräte, Plans sind Wartungspläne.
	EChecks, Plans int
	// Soon sind Prüfungen in den nächsten ChecksDueSoon Tagen, Reached die davon genau am letzten Tag.
	Soon, Reached int
}

// ChecksDueSoon ist der Vorlauf in Tagen.
const ChecksDueSoon = 14

// CheckNoticeRepository liefert die Prüfungen aller Firmen.
type CheckNoticeRepository interface {
	ChecksDue(ctx context.Context, day string) ([]ChecksDue, error)
}
