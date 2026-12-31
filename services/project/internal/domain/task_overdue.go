package domain

import (
	"context"

	"github.com/google/uuid"
)

// OverdueTaskList sind die überfälligen Aufgaben einer Person, die älteste zuerst.
type OverdueTaskList struct {
	TenantID uuid.UUID
	UserID   uuid.UUID
	Titles   []string
}

// OverdueTaskSource liefert die Aufgaben aller Firmen, die schon vor day fällig waren.
type OverdueTaskSource interface {
	OverduePerPerson(ctx context.Context, day string) ([]OverdueTaskList, error)
}
