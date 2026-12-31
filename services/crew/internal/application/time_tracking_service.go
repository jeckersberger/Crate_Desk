package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

// CheckInRequest starts a timer. Without a crew member it applies to the caller's own member.
type CheckInRequest struct {
	CrewMemberID uuid.UUID  `json:"crew_member_id"`
	AssignmentID *uuid.UUID `json:"assignment_id"`
	ProjectID    *uuid.UUID `json:"project_id"`
	Activity     string     `json:"activity"`
	Notes        string     `json:"notes"`
}

// BreakRequest names the person whose break starts or ends.
type BreakRequest struct {
	CrewMemberID uuid.UUID `json:"crew_member_id"`
}

// CheckOutRequest stops the timer, by default now and with the recorded breaks.
// CheckOutTime states the real end of a forgotten timer.
type CheckOutRequest struct {
	CrewMemberID uuid.UUID  `json:"crew_member_id"`
	CheckOutTime *time.Time `json:"check_out_time"`
	BreakMinutes *int       `json:"break_minutes"`
	Notes        *string    `json:"notes"`
}

// TimeEntryInput are the values of an entry added or corrected by hand.
type TimeEntryInput struct {
	AssignmentID *uuid.UUID `json:"assignment_id"`
	ProjectID    *uuid.UUID `json:"project_id"`
	Activity     string     `json:"activity"`
	CheckInTime  time.Time  `json:"check_in_time"`
	CheckOutTime *time.Time `json:"check_out_time"`
	BreakMinutes int        `json:"break_minutes"`
	Notes        string     `json:"notes"`
}

// CreateTimeEntryRequest adds a completed entry.
type CreateTimeEntryRequest struct {
	CrewMemberID uuid.UUID `json:"crew_member_id"`
	TimeEntryInput
}

// CorrectTimeEntryRequest replaces the values of an entry and says why.
type CorrectTimeEntryRequest struct {
	TimeEntryInput
	Reason string `json:"reason"`
}

// CancelTimeEntryRequest says why an entry no longer counts.
type CancelTimeEntryRequest struct {
	Reason string `json:"reason"`
}

// Caller is the signed-in user on whose behalf the service acts.
type Caller struct {
	domain.Actor
	TenantID      uuid.UUID
	Authorization string
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// TimeTrackingService implements time tracking. Managers act for everyone,
// all other roles only for the crew member linked to their account.
type TimeTrackingService struct {
	entries     domain.TimeEntryRepository
	members     domain.CrewMemberRepository
	assignments domain.AssignmentRepository
	projects    domain.ProjectDirectory
	now         func() time.Time
	logger      zerolog.Logger
}

// NewTimeTrackingService constructs a new TimeTrackingService.
func NewTimeTrackingService(entries domain.TimeEntryRepository, members domain.CrewMemberRepository, assignments domain.AssignmentRepository, projects domain.ProjectDirectory, logger zerolog.Logger) *TimeTrackingService {
	// PostgreSQL speichert Mikrosekunden; genauer darf die Uhr hier nicht sein.
	now := func() time.Time { return time.Now().Truncate(time.Microsecond) }
	return &TimeTrackingService{entries: entries, members: members, assignments: assignments, projects: projects, now: now,
		logger: logger.With().Str("service", "time_tracking").Logger()}
}

// person returns the crew member the caller may act for.
func (s *TimeTrackingService) person(ctx context.Context, caller Caller, memberID uuid.UUID) (*domain.CrewMember, error) {
	if caller.ManagesCrew() {
		if memberID == uuid.Nil {
			return nil, domain.ErrCrewMemberIDRequired
		}
		return s.members.GetByID(ctx, memberID, caller.TenantID)
	}
	own, err := s.members.GetByUserID(ctx, caller.TenantID, caller.ID)
	switch {
	case err != nil:
		return nil, err
	case own == nil:
		return nil, domain.ErrAccountNotLinked
	case memberID != uuid.Nil && memberID != own.ID:
		return nil, domain.ErrOwnTimesOnly
	}
	return own, nil
}

// place checks assignment and project and derives the project from the assignment.
func (s *TimeTrackingService) place(ctx context.Context, caller Caller, memberID uuid.UUID, assignmentID, projectID *uuid.UUID) (*uuid.UUID, error) {
	if assignmentID != nil {
		assignment, err := s.assignments.GetByID(ctx, *assignmentID, caller.TenantID)
		if err != nil {
			return nil, err
		}
		if assignment.CrewMemberID != memberID || projectID != nil && *projectID != assignment.ProjectID {
			return nil, domain.ErrAssignmentMismatch
		}
		return &assignment.ProjectID, nil
	}
	if projectID != nil {
		if _, err := s.projects.Name(ctx, caller.Authorization, caller.TenantID, *projectID); err != nil {
			return nil, err
		}
	}
	return projectID, nil
}

func (s *TimeTrackingService) logged(entry *domain.TimeEntry, action string, caller Caller) *domain.TimeEntry {
	s.logger.Info().Str("time_entry_id", entry.ID.String()).Str("action", action).Str("actor_id", caller.ID.String()).
		Str("tenant_id", caller.TenantID.String()).Msg("time entry changed")
	return entry
}

func (s *TimeTrackingService) add(ctx context.Context, caller Caller, member *domain.CrewMember, action string, entry *domain.TimeEntry) (*domain.TimeEntry, error) {
	projectID, err := s.place(ctx, caller, member.ID, entry.AssignmentID, entry.ProjectID)
	if err != nil {
		return nil, err
	}
	entry.ID, entry.TenantID, entry.CrewMemberID, entry.ProjectID = uuid.New(), caller.TenantID, member.ID, projectID
	entry.CrewMemberName = member.FirstName + " " + member.LastName
	if err := s.entries.Add(ctx, entry, domain.TimeEntryChange{Action: action, Actor: caller.Actor}); err != nil {
		return nil, err
	}
	return s.logged(entry, action, caller), nil
}

// CheckIn starts a timer.
func (s *TimeTrackingService) CheckIn(ctx context.Context, caller Caller, req CheckInRequest) (*domain.TimeEntry, error) {
	member, err := s.person(ctx, caller, req.CrewMemberID)
	if err != nil {
		return nil, err
	}
	if !member.IsActive {
		return nil, domain.ErrCrewMemberInactive
	}
	entry := &domain.TimeEntry{AssignmentID: req.AssignmentID, ProjectID: req.ProjectID, CheckInTime: s.now(), Status: domain.TimeEntryStatusActive}
	if err := entry.Describe(req.Activity, req.Notes); err != nil {
		return nil, err
	}
	return s.add(ctx, caller, member, domain.TimeActionStarted, entry)
}

// running changes the running timer of a person.
func (s *TimeTrackingService) running(ctx context.Context, caller Caller, memberID uuid.UUID, action string, apply func(*domain.TimeEntry) error) (*domain.TimeEntry, error) {
	member, err := s.person(ctx, caller, memberID)
	if err != nil {
		return nil, err
	}
	active, err := s.entries.GetActiveByMember(ctx, member.ID, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if active == nil {
		return nil, domain.ErrNoActiveCheckIn
	}
	entry, err := s.entries.Modify(ctx, caller.TenantID, active.ID, domain.TimeEntryChange{Action: action, Actor: caller.Actor}, apply)
	if err != nil {
		return nil, err
	}
	return s.logged(entry, action, caller), nil
}

// StartBreak begins a break of the running timer.
func (s *TimeTrackingService) StartBreak(ctx context.Context, caller Caller, req BreakRequest) (*domain.TimeEntry, error) {
	return s.running(ctx, caller, req.CrewMemberID, domain.TimeActionBreakStarted, func(e *domain.TimeEntry) error { return e.StartBreak(s.now()) })
}

// EndBreak ends the running break.
func (s *TimeTrackingService) EndBreak(ctx context.Context, caller Caller, req BreakRequest) (*domain.TimeEntry, error) {
	return s.running(ctx, caller, req.CrewMemberID, domain.TimeActionBreakEnded, func(e *domain.TimeEntry) error { return e.EndBreak(s.now()) })
}

// CheckOut stops the running timer.
func (s *TimeTrackingService) CheckOut(ctx context.Context, caller Caller, req CheckOutRequest) (*domain.TimeEntry, error) {
	return s.running(ctx, caller, req.CrewMemberID, domain.TimeActionStopped, func(e *domain.TimeEntry) error {
		if req.Notes != nil {
			if err := e.Describe(e.Activity, *req.Notes); err != nil {
				return err
			}
		}
		now := s.now()
		end := now
		if req.CheckOutTime != nil {
			end = *req.CheckOutTime
		}
		return e.Stop(end, req.BreakMinutes, now)
	})
}

// CreateManualEntry adds a completed entry, also for people who are inactive by now.
func (s *TimeTrackingService) CreateManualEntry(ctx context.Context, caller Caller, req CreateTimeEntryRequest) (*domain.TimeEntry, error) {
	member, err := s.person(ctx, caller, req.CrewMemberID)
	if err != nil {
		return nil, err
	}
	entry := &domain.TimeEntry{AssignmentID: req.AssignmentID, ProjectID: req.ProjectID}
	if err := entry.Describe(req.Activity, req.Notes); err != nil {
		return nil, err
	}
	if req.CheckOutTime == nil {
		return nil, domain.ErrInvalidTimeRange
	}
	if err := entry.SetWork(req.CheckInTime, *req.CheckOutTime, req.BreakMinutes, s.now()); err != nil {
		return nil, err
	}
	return s.add(ctx, caller, member, domain.TimeActionAdded, entry)
}

// visible returns an entry only if the caller may see the person it belongs to.
func (s *TimeTrackingService) visible(ctx context.Context, caller Caller, id uuid.UUID) (*domain.TimeEntry, error) {
	entry, err := s.entries.GetByID(ctx, caller.TenantID, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.person(ctx, caller, entry.CrewMemberID); err != nil {
		return nil, err
	}
	return entry, nil
}

func sameID(a, b *uuid.UUID) bool { return a == b || a != nil && b != nil && *a == *b }

// Correct replaces the values of an entry. Reason, old and new values go to the log.
func (s *TimeTrackingService) Correct(ctx context.Context, caller Caller, id uuid.UUID, req CorrectTimeEntryRequest) (*domain.TimeEntry, error) {
	reason, err := domain.ValidReason(req.Reason)
	if err != nil {
		return nil, err
	}
	current, err := s.visible(ctx, caller, id)
	if err != nil {
		return nil, err
	}
	// Eine unveränderte Zuordnung wird nicht erneut geprüft, das Projekt kann inzwischen gelöscht sein.
	projectID := req.ProjectID
	if !sameID(req.AssignmentID, current.AssignmentID) || !sameID(req.ProjectID, current.ProjectID) {
		if projectID, err = s.place(ctx, caller, current.CrewMemberID, req.AssignmentID, req.ProjectID); err != nil {
			return nil, err
		}
	}
	change := domain.TimeEntryChange{Action: domain.TimeActionCorrected, Reason: reason, Actor: caller.Actor}
	entry, err := s.entries.Modify(ctx, caller.TenantID, id, change, func(e *domain.TimeEntry) error {
		if err := e.Describe(req.Activity, req.Notes); err != nil {
			return err
		}
		e.AssignmentID, e.ProjectID = req.AssignmentID, projectID
		return e.CorrectTimes(req.CheckInTime, req.CheckOutTime, req.BreakMinutes, s.now())
	})
	if err != nil {
		return nil, err
	}
	return s.logged(entry, change.Action, caller), nil
}

// Cancel keeps the entry and its log, but it no longer counts.
func (s *TimeTrackingService) Cancel(ctx context.Context, caller Caller, id uuid.UUID, req CancelTimeEntryRequest) (*domain.TimeEntry, error) {
	reason, err := domain.ValidReason(req.Reason)
	if err != nil {
		return nil, err
	}
	change := domain.TimeEntryChange{Action: domain.TimeActionCancelled, Reason: reason, Actor: caller.Actor}
	entry, err := s.entries.Modify(ctx, caller.TenantID, id, change, (*domain.TimeEntry).Cancel)
	if err != nil {
		return nil, err
	}
	return s.logged(entry, change.Action, caller), nil
}
