package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const dateLayout = "2006-01-02"

// MaintenanceLog ist ein Eintrag im Verlauf einer Aufgabe.
type MaintenanceLog struct {
	ID          uuid.UUID  `json:"id"`
	TaskID      uuid.UUID  `json:"task_id"`
	TenantID    uuid.UUID  `json:"tenant_id"`
	Action      string     `json:"action"`
	PerformedBy *uuid.UUID `json:"performed_by,omitempty"`
	Notes       string     `json:"notes,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ChecklistItem ist ein Prüfpunkt einer Aufgabe.
type ChecklistItem struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

type LogFilter struct {
	Page    int
	PerPage int
}

// CleanDate prüft ein Kalenderdatum im Format JJJJ-MM-TT.
func CleanDate(value string) (string, error) {
	value = strings.TrimSpace(value)
	if _, err := time.Parse(dateLayout, value); err != nil {
		return "", ErrInvalidDate
	}
	return value, nil
}

func addDays(date string, days int) string {
	parsed, err := time.Parse(dateLayout, date)
	if err != nil {
		return date
	}
	return parsed.AddDate(0, 0, days).Format(dateLayout)
}

func cleanName(value string, required error) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", required
	}
	if utf8.RuneCountInString(value) > 255 {
		return "", ErrTextTooLong
	}
	return value, nil
}

func cleanStepText(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > 500 {
		return "", ErrInvalidChecklist
	}
	return value, nil
}

const maxChecklistItems = 100

// CleanChecklist prüft die Prüfpunkte einer Aufgabe.
func CleanChecklist(items []ChecklistItem) ([]ChecklistItem, error) {
	if len(items) > maxChecklistItems {
		return nil, ErrInvalidChecklist
	}
	cleaned := make([]ChecklistItem, 0, len(items))
	for _, item := range items {
		text, err := cleanStepText(item.Text)
		if err != nil {
			return nil, err
		}
		cleaned = append(cleaned, ChecklistItem{Text: text, Done: item.Done})
	}
	return cleaned, nil
}

// CleanSteps prüft die Prüfschritte eines Wartungsplans.
func CleanSteps(steps []string) ([]string, error) {
	if len(steps) > maxChecklistItems {
		return nil, ErrInvalidChecklist
	}
	cleaned := make([]string, 0, len(steps))
	for _, step := range steps {
		text, err := cleanStepText(step)
		if err != nil {
			return nil, err
		}
		cleaned = append(cleaned, text)
	}
	return cleaned, nil
}
