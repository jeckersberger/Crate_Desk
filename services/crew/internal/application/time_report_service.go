package application

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // Das Laufzeitbild enthält keine Zeitzonen.

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// reportZone bestimmt Kalendertage und die Uhrzeiten im Export.
var reportZone = func() *time.Location {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return zone
}()

// TimeQuery are the raw filters of a list, summary or export.
type TimeQuery struct {
	MemberID  *uuid.UUID
	ProjectID *uuid.UUID
	// From and To are calendar days (inclusive) or RFC 3339 times (To exclusive).
	From, To string
}

func parseBound(value string, wholeDay bool) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	if exact, err := time.Parse(time.RFC3339, value); err == nil {
		return &exact, nil
	}
	day, err := time.ParseInLocation("2006-01-02", value, reportZone)
	if err != nil {
		return nil, domain.ErrInvalidDateFormat
	}
	if wholeDay {
		day = day.AddDate(0, 0, 1)
	}
	return &day, nil
}

// list returns the entries the caller may see. Without a period the last 30 days
// count, except for a single project, which is shown completely.
func (s *TimeTrackingService) list(ctx context.Context, caller Caller, query TimeQuery) ([]*domain.TimeEntry, error) {
	filter := domain.TimeEntryFilter{MemberID: query.MemberID, ProjectID: query.ProjectID}
	if !caller.ManagesCrew() {
		requested := uuid.Nil
		if query.MemberID != nil {
			requested = *query.MemberID
		}
		own, err := s.person(ctx, caller, requested)
		if err != nil {
			return nil, err
		}
		filter.MemberID = &own.ID
	}
	var err error
	if filter.From, err = parseBound(query.From, false); err != nil {
		return nil, err
	}
	if filter.To, err = parseBound(query.To, true); err != nil {
		return nil, err
	}
	if filter.From != nil && filter.To != nil && !filter.To.After(*filter.From) {
		return nil, domain.ErrEndBeforeStart
	}
	if filter.From == nil && filter.To == nil && query.ProjectID == nil {
		from := s.now().AddDate(0, 0, -30)
		filter.From = &from
	}
	return s.entries.List(ctx, caller.TenantID, filter)
}

// ListEntries returns the matching entries, newest first.
func (s *TimeTrackingService) ListEntries(ctx context.Context, caller Caller, query TimeQuery) ([]*domain.TimeEntry, error) {
	return s.list(ctx, caller, query)
}

// Summary returns the totals of the matching entries.
func (s *TimeTrackingService) Summary(ctx context.Context, caller Caller, query TimeQuery) (*domain.TimeSummary, error) {
	entries, err := s.list(ctx, caller, query)
	if err != nil {
		return nil, err
	}
	return domain.SummarizeTimes(entries, reportZone), nil
}

// GetActiveEntry returns the running timer of a person, or nil.
func (s *TimeTrackingService) GetActiveEntry(ctx context.Context, caller Caller, memberID uuid.UUID) (*domain.TimeEntry, error) {
	member, err := s.person(ctx, caller, memberID)
	if err != nil {
		return nil, err
	}
	return s.entries.GetActiveByMember(ctx, member.ID, caller.TenantID)
}

// History returns the log of an entry, newest first.
func (s *TimeTrackingService) History(ctx context.Context, caller Caller, id uuid.UUID) ([]*domain.TimeEntryEvent, error) {
	if _, err := s.visible(ctx, caller, id); err != nil {
		return nil, err
	}
	return s.entries.ListEvents(ctx, caller.TenantID, id)
}

// projectNames looks up all projects of the entries. A deleted project gets a
// placeholder; if the project service is down the export fails instead of being incomplete.
func (s *TimeTrackingService) projectNames(ctx context.Context, caller Caller, entries []*domain.TimeEntry) (map[uuid.UUID]string, error) {
	names := map[uuid.UUID]string{}
	for _, entry := range entries {
		if entry.ProjectID != nil {
			names[*entry.ProjectID] = ""
		}
	}
	ids := make([]uuid.UUID, 0, len(names))
	for id := range names {
		ids = append(ids, id)
	}
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed error
		slots  = make(chan struct{}, 8)
	)
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			name, err := s.projects.Name(ctx, caller.Authorization, caller.TenantID, id)
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, domain.ErrTimeProjectNotFound) {
				name, err = "Nicht mehr vorhandenes Projekt", nil
			}
			if err != nil {
				failed = err
			}
			names[id] = name
		}()
	}
	wg.Wait()
	return names, failed
}

// ExportCSV returns the matching entries for German spreadsheets: semicolons,
// decimal commas and local times. Cancelled entries are left out.
func (s *TimeTrackingService) ExportCSV(ctx context.Context, caller Caller, query TimeQuery) ([]byte, error) {
	entries, err := s.list(ctx, caller, query)
	if err != nil {
		return nil, err
	}
	names, err := s.projectNames(ctx, caller, entries)
	if err != nil {
		return nil, err
	}
	buf := bytes.NewBufferString("\ufeff")
	writer := csv.NewWriter(buf)
	writer.Comma, writer.UseCRLF = ';', true
	_ = writer.Write([]string{"Person", "Beginn", "Ende", "Pause (Minuten)", "Arbeitszeit (Minuten)", "Arbeitszeit (Stunden)", "Projekt", "Tätigkeit", "Notiz"})
	for _, e := range entries {
		if e.Status == domain.TimeEntryStatusCancelled {
			continue
		}
		end, minutes, hours, project := "läuft", "", "", ""
		if e.CheckOutTime != nil {
			end = localTime(*e.CheckOutTime)
		}
		if e.DurationMinutes != nil {
			minutes = strconv.Itoa(*e.DurationMinutes)
			hours = strings.Replace(fmt.Sprintf("%.2f", float64(*e.DurationMinutes)/60), ".", ",", 1)
		}
		if e.ProjectID != nil {
			project = names[*e.ProjectID]
		}
		_ = writer.Write([]string{plainCell(e.CrewMemberName), localTime(e.CheckInTime), end, strconv.Itoa(e.BreakMinutes), minutes, hours,
			plainCell(project), plainCell(e.Activity), plainCell(e.Notes)})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("export csv: %w", err)
	}
	return buf.Bytes(), nil
}

func localTime(t time.Time) string { return t.In(reportZone).Format("02.01.2006 15:04") }

// plainCell keeps spreadsheets from running a text as a formula.
func plainCell(value string) string {
	if value != "" && strings.ContainsAny(value[:1], "=+-@\t\r") {
		return "'" + value
	}
	return value
}
