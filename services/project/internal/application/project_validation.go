package application

import (
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// maxProjectBudget is the largest accepted budget in cents.
const maxProjectBudget = 99_999_999_999

func invalidProject(message string) error {
	return apperrors.Wrap(apperrors.ErrBadRequest, message)
}

func validateProjectBudget(budget int64) error {
	if budget < 0 {
		return invalidProject("Das Budget darf nicht negativ sein")
	}
	if budget > maxProjectBudget {
		return invalidProject("Das Budget ist zu groß")
	}
	return nil
}

// validateProjectFields mirrors the column limits, so that an oversized value is
// reported to the caller instead of failing inside the database.
func validateProjectFields(p *domain.Project) error {
	if strings.TrimSpace(p.Name) == "" {
		return invalidProject("Der Projektname ist erforderlich")
	}
	for _, field := range []struct {
		label, value string
		limit        int
	}{
		{"Der Projektname", p.Name, 255},
		{"Die Projektnummer", p.ProjectNumber, 50},
		{"Der Ansprechpartner", p.ContactName, 255},
		{"Die E-Mail-Adresse", p.ContactEmail, 255},
		{"Die Telefonnummer", p.ContactPhone, 100},
		{"Der Veranstaltungsort", p.VenueName, 255},
		{"Die Farbe", p.Color, 7},
		{"Die Währung", p.Currency, 3},
	} {
		if utf8.RuneCountInString(field.value) > field.limit {
			return apperrors.Wrap(apperrors.ErrBadRequest, field.label+" ist zu lang")
		}
	}
	return nil
}

// parseProjectDate accepts the API format and the German notation. An empty
// value means that no date is set.
func parseProjectDate(raw, label string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	for _, layout := range []string{"2006-01-02", "2.1.2006"} {
		if value, err := time.Parse(layout, raw); err == nil && value.Year() >= 1900 {
			return &value, nil
		}
	}
	return nil, invalidProject(label + " ist ungültig (JJJJ-MM-TT oder TT.MM.JJJJ)")
}

// projectTimes are the dates and exact times of a request; nil means unchanged.
type projectTimes struct {
	startDate, endDate, setupDate, teardownDate *string
	startAt, endAt, setupAt, teardownAt         *string
}

// applyProjectDates sets the supplied dates and times and checks the resulting
// period.
func applyProjectDates(p *domain.Project, t projectTimes) error {
	changed := false
	for _, field := range []struct {
		rawDate, rawTime *string
		label            string
		date, at         **time.Time
		end              bool
	}{
		{t.startDate, t.startAt, "Das Startdatum", &p.StartDate, &p.StartAt, false},
		{t.endDate, t.endAt, "Das Enddatum", &p.EndDate, &p.EndAt, true},
		{t.setupDate, t.setupAt, "Das Aufbaudatum", &p.SetupDate, &p.SetupAt, false},
		{t.teardownDate, t.teardownAt, "Das Abbaudatum", &p.TeardownDate, &p.TeardownAt, true},
	} {
		if field.rawDate == nil && field.rawTime == nil {
			continue
		}
		changed = true
		if field.rawTime != nil && strings.TrimSpace(*field.rawTime) != "" {
			at, err := rental.ParseMoment(strings.TrimSpace(*field.rawTime))
			if err != nil {
				return invalidProject(field.label + " hat eine ungültige Uhrzeit")
			}
			date := rental.Day(at)
			if field.end {
				date = rental.LastDay(at)
			}
			*field.date, *field.at = &date, &at
			// Midnight is where a whole day begins and ends anyway.
			if rental.Midnight(at) {
				*field.at = nil
			}
			continue
		}
		if field.rawDate != nil {
			date, err := parseProjectDate(*field.rawDate, field.label)
			if err != nil {
				return err
			}
			// Callers that only know dates must not lose a time by saving.
			if field.rawTime == nil && date != nil && *field.date != nil && date.Equal(**field.date) {
				continue
			}
			*field.date = date
		}
		*field.at = nil
	}
	p.FillOccupancy()
	if !changed {
		return nil
	}
	if p.StartDate != nil && p.EndDate != nil && p.EndDate.Before(*p.StartDate) {
		return invalidProject("Das Enddatum darf nicht vor dem Startdatum liegen")
	}
	if from, until := p.RentalPeriod(); from != nil && until != nil && !until.After(*from) {
		return invalidProject("Das Mietende muss nach dem Mietbeginn liegen")
	}
	if p.SetupDate != nil && p.TeardownDate != nil && p.TeardownDate.Before(*p.SetupDate) {
		return invalidProject("Das Abbaudatum darf nicht vor dem Aufbaudatum liegen")
	}
	if from, until := p.Occupancy(); from != nil && until != nil && !until.After(*from) {
		return invalidProject("Der Abbau muss nach dem Aufbau enden")
	}
	return nil
}

func calendarRange(from, to string) (time.Time, time.Time, error) {
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return time.Time{}, time.Time{}, invalidProject("from muss JJJJ-MM-TT sein")
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil || end.Before(start) {
		return time.Time{}, time.Time{}, invalidProject("to muss JJJJ-MM-TT sein und darf nicht vor from liegen")
	}
	return start, end, nil
}
