package domain

import (
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	dayFormat     = "2006-01-02"
	maxNoteLength = 5000
	maxHourlyRate = 1_000_000 // Cent
	maxSkills     = 50
)

func tidyText(label string, value *string, max int) error {
	*value = strings.TrimSpace(*value)
	if !utf8.ValidString(*value) || strings.ContainsRune(*value, 0) {
		return invalid(label + " enthält ungültige Zeichen.")
	}
	if utf8.RuneCountInString(*value) > max {
		return invalid(label + " darf höchstens " + strconv.Itoa(max) + " Zeichen lang sein.")
	}
	return nil
}

type textField struct {
	label string
	value *string
	max   int
}

func tidyTexts(fields ...textField) error {
	for _, field := range fields {
		if err := tidyText(field.label, field.value, field.max); err != nil {
			return err
		}
	}
	return nil
}

// NormalizeNotes kürzt Leerraum und prüft die Länge einer Notiz.
func NormalizeNotes(notes *string) error { return tidyText("Die Notiz", notes, maxNoteLength) }

// Normalize bereinigt die Texte und prüft das Crew-Mitglied.
func (m *CrewMember) Normalize() error {
	err := tidyTexts(
		textField{"Der Vorname", &m.FirstName, 255}, textField{"Der Nachname", &m.LastName, 255}, textField{"Die E-Mail-Adresse", &m.Email, 255},
		textField{"Die Telefonnummer", &m.Phone, 100}, textField{"Die Rolle", &m.Role, 100}, textField{"Die Notiz", &m.Notes, maxNoteLength},
	)
	if err != nil {
		return err
	}
	if m.FirstName == "" || m.LastName == "" {
		return ErrFirstNameRequired
	}
	if m.Role == "" {
		m.Role = "technician"
	}
	if m.Email != "" {
		if address, err := mail.ParseAddress(m.Email); err != nil || address.Address != m.Email {
			return invalid("Die E-Mail-Adresse ist ungültig.")
		}
	}
	if m.HourlyRate < 0 || m.HourlyRate > maxHourlyRate {
		return invalid("Der Stundensatz muss zwischen 0 und 10.000 Euro liegen.")
	}
	if len(m.Skills) > maxSkills {
		return invalid("Es sind höchstens " + strconv.Itoa(maxSkills) + " Fähigkeiten möglich.")
	}
	skills, seen := make([]string, 0, len(m.Skills)), map[string]bool{}
	for _, skill := range m.Skills {
		if err := tidyText("Eine Fähigkeit", &skill, 100); err != nil {
			return err
		}
		if key := strings.ToLower(skill); skill != "" && !seen[key] {
			seen[key] = true
			skills = append(skills, skill)
		}
	}
	m.Skills = skills
	return nil
}

func validDay(value string) (time.Time, error) {
	day, err := time.Parse(dayFormat, value)
	if err != nil || day.Year() < 1900 || day.Year() > 2200 {
		return time.Time{}, ErrInvalidDateFormat
	}
	return day, nil
}

// Normalize bereinigt die Texte und prüft die Qualifikation.
func (q *CrewQualification) Normalize() error {
	err := tidyTexts(textField{"Die Bezeichnung", &q.Name, 255}, textField{"Die Nachweisnummer", &q.CertificateNumber, 255}, textField{"Die Notiz", &q.Notes, maxNoteLength})
	if err != nil {
		return err
	}
	if q.Name == "" {
		return ErrQualificationName
	}
	var issued, expires time.Time
	if q.IssuedAt != "" {
		if issued, err = validDay(q.IssuedAt); err != nil {
			return err
		}
	}
	if q.ExpiresAt != "" {
		if expires, err = validDay(q.ExpiresAt); err != nil {
			return err
		}
	}
	if !issued.IsZero() && !expires.IsZero() && expires.Before(issued) {
		return invalid("Das Ablaufdatum darf nicht vor dem Ausstellungsdatum liegen.")
	}
	return nil
}
