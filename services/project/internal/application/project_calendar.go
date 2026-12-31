package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ---------------------------------------------------------------------------
// Calendar
// ---------------------------------------------------------------------------

// CalendarEvent is a lightweight projection of a project for calendar display.
type CalendarEvent struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	StartDate string    `json:"start_date"`
	EndDate   string    `json:"end_date"`
	// Exact times, only set where the project has them.
	StartAt *time.Time `json:"start_at,omitempty"`
	EndAt   *time.Time `json:"end_at,omitempty"`
	// Including setup and dismantling, the end is excluded.
	OccupiedFrom  *time.Time `json:"occupied_from,omitempty"`
	OccupiedUntil *time.Time `json:"occupied_until,omitempty"`
	Status        string     `json:"status"`
	Color         string     `json:"color"`
	// Customer is the contact person; the customer record itself is owned by the
	// customer service and referenced by CustomerID.
	Customer   string     `json:"customer"`
	CustomerID *uuid.UUID `json:"customer_id"`
	VenueName  string     `json:"venue_name"`
}

// GetCalendar returns projects within a date range as calendar events.
func (s *ProjectService) GetCalendar(ctx context.Context, tenantID uuid.UUID, from, to string) ([]CalendarEvent, error) {
	fromTime, toTime, err := calendarRange(from, to)
	if err != nil {
		return nil, err
	}

	projects, err := s.projectRepo.GetByDateRange(ctx, tenantID, fromTime, toTime)
	if err != nil {
		return nil, fmt.Errorf("get calendar: %w", err)
	}

	events := make([]CalendarEvent, 0, len(projects))
	for _, p := range projects {
		color := p.Color
		if color == "" {
			color = domain.StatusColor(p.Status)
		}

		ev := CalendarEvent{
			ID:         p.ID,
			Title:      p.Name,
			Status:     p.Status,
			Color:      color,
			Customer:   p.ContactName,
			CustomerID: p.CustomerID,
			VenueName:  p.VenueName,
			StartAt:    p.StartAt,
			EndAt:      p.EndAt,
		}
		ev.OccupiedFrom, ev.OccupiedUntil = p.Occupancy()
		if p.StartDate != nil {
			ev.StartDate = p.StartDate.Format("2006-01-02")
		}
		if p.EndDate != nil {
			ev.EndDate = p.EndDate.Format("2006-01-02")
		}
		events = append(events, ev)
	}

	return events, nil
}

// icsStatus maps project statuses to iCalendar STATUS values.
func icsStatus(status string) string {
	switch status {
	case domain.ProjectStatusConfirmed, domain.ProjectStatusActive,
		domain.ProjectStatusInPreparation, domain.ProjectStatusCompleted,
		domain.ProjectStatusInvoiced:
		return "CONFIRMED"
	case domain.ProjectStatusInquiry, domain.ProjectStatusOfferSent:
		return "TENTATIVE"
	case domain.ProjectStatusCancelled:
		return "CANCELLED"
	default:
		return "CONFIRMED"
	}
}

// ExportICS returns an iCalendar (RFC 5545) representation of projects in a date range.
func (s *ProjectService) ExportICS(ctx context.Context, tenantID uuid.UUID, from, to string) (string, error) {
	fromTime, toTime, err := calendarRange(from, to)
	if err != nil {
		return "", err
	}

	projects, err := s.projectRepo.GetByDateRange(ctx, tenantID, fromTime, toTime)
	if err != nil {
		return "", fmt.Errorf("export ics: %w", err)
	}

	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	b.WriteString("VERSION:2.0\r\n")
	b.WriteString("PRODID:-//CrateDesk//Events//DE\r\n")
	b.WriteString("CALSCALE:GREGORIAN\r\n")
	b.WriteString("METHOD:PUBLISH\r\n")

	for _, p := range projects {
		b.WriteString("BEGIN:VEVENT\r\n")
		b.WriteString(fmt.Sprintf("UID:%s@cratedesk\r\n", p.ID.String()))
		// Both ends need the same kind of value, so one exact time makes both exact.
		if from, until := p.RentalPeriod(); from != nil && until != nil && (p.StartAt != nil || p.EndAt != nil) {
			b.WriteString("DTSTART:" + from.Format(icsMoment) + "\r\n")
			b.WriteString("DTEND:" + until.Format(icsMoment) + "\r\n")
			writeICSDetails(&b, p)
			continue
		}
		if p.StartDate != nil {
			b.WriteString(fmt.Sprintf("DTSTART;VALUE=DATE:%s\r\n", p.StartDate.Format("20060102")))
		}
		if p.EndDate != nil {
			// iCal DATE end is exclusive, so add one day.
			endExclusive := p.EndDate.AddDate(0, 0, 1)
			b.WriteString(fmt.Sprintf("DTEND;VALUE=DATE:%s\r\n", endExclusive.Format("20060102")))
		}
		writeICSDetails(&b, p)
	}

	b.WriteString("END:VCALENDAR\r\n")
	return b.String(), nil
}

const icsMoment = "20060102T150405Z"

func writeICSDetails(b *strings.Builder, p *domain.Project) {
	b.WriteString(fmt.Sprintf("SUMMARY:%s\r\n", escapeICS(p.Name)))
	if p.VenueName != "" {
		b.WriteString(fmt.Sprintf("LOCATION:%s\r\n", escapeICS(p.VenueName)))
	}
	if p.Description != "" {
		b.WriteString(fmt.Sprintf("DESCRIPTION:%s\r\n", escapeICS(p.Description)))
	}
	b.WriteString(fmt.Sprintf("STATUS:%s\r\n", icsStatus(p.Status)))
	b.WriteString(fmt.Sprintf("DTSTAMP:%s\r\n", p.CreatedAt.UTC().Format(icsMoment)))
	b.WriteString("END:VEVENT\r\n")
}

// escapeICS escapes special characters in iCalendar text values.
func escapeICS(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, ";", "\\;")
	s = strings.ReplaceAll(s, ",", "\\,")
	// A lone carriage return would end the line for many calendar programs.
	s = strings.NewReplacer("\r\n", "\\n", "\r", "\\n", "\n", "\\n").Replace(s)
	return s
}
