package application

import (
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

// set copies an optional request value into the stored one.
func set[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

// today is the calendar date at the business location; the servers run in UTC.
func today() string {
	now := time.Now()
	if berlin, err := time.LoadLocation("Europe/Berlin"); err == nil {
		now = now.In(berlin)
	}
	return now.Format("2006-01-02")
}

func parseReference(value, label string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, domain.Invalid(label + ": ungültige Kennung")
	}
	return id, nil
}
