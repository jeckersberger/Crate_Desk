package application

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

func validAssignmentStatus(status string) bool {
	return status == domain.AssignmentStatusPlanned || status == domain.AssignmentStatusConfirmed ||
		status == domain.AssignmentStatusActive || status == domain.AssignmentStatusCompleted ||
		status == domain.AssignmentStatusCancelled
}

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

// CreateAssignmentRequest holds the data needed to create a new crew assignment.
type CreateAssignmentRequest struct {
	// ID macht eine Wiederholung erkennbar; leer für einen neuen Einsatz.
	ID           uuid.UUID `json:"id"`
	ProjectID    uuid.UUID `json:"project_id"`
	Role         string    `json:"role,omitempty"`
	StartDate    string    `json:"start_date,omitempty"`
	EndDate      string    `json:"end_date,omitempty"`
	HoursPlanned float64   `json:"hours_planned,omitempty"`
	Status       string    `json:"status,omitempty"`
	Notes        string    `json:"notes,omitempty"`
	// Mit StartsAt und EndsAt ersetzt der genaue Zeitraum die Kalendertage und wird
	// gegen andere Einsätze und Abwesenheiten geprüft.
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	Place    string     `json:"place"`
	// AllowOverlap teilt trotz eines anderen Einsatzes am selben Tag ein. Genaue
	// Zeiten dürfen sich nie überschneiden.
	AllowOverlap bool `json:"allow_overlap"`
	// Authorization ist der Anmeldenachweis des Aufrufers für die Frage nach dem Projektnamen.
	Authorization string `json:"-"`
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// AssignmentService implements the application-level use cases for crew assignments.
type AssignmentService struct {
	assignmentRepo domain.AssignmentRepository
	memberRepo     domain.CrewMemberRepository
	projects       domain.ProjectDirectory
	wake           func()
	logger         zerolog.Logger
}

// Announce ergänzt Hinweise an die eingeteilte Person: projects nennt den
// Projektnamen, wake stößt den Versand an.
func (s *AssignmentService) Announce(projects domain.ProjectDirectory, wake func()) {
	s.projects, s.wake = projects, wake
}

// projectName fehlt lieber im Hinweis, als dass eine Störung das Einteilen aufhält.
func (s *AssignmentService) projectName(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) string {
	if s.projects == nil || authorization == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	name, err := s.projects.Name(ctx, authorization, tenantID, projectID)
	if err != nil {
		s.logger.Warn().Err(err).Str("project_id", projectID.String()).Msg("project name for notification unknown")
		return ""
	}
	return name
}

func (s *AssignmentService) announce() {
	if s.wake != nil {
		s.wake()
	}
}

// NewAssignmentService constructs a new AssignmentService.
func NewAssignmentService(
	assignmentRepo domain.AssignmentRepository,
	memberRepo domain.CrewMemberRepository,
	logger zerolog.Logger,
) *AssignmentService {
	return &AssignmentService{
		assignmentRepo: assignmentRepo,
		memberRepo:     memberRepo,
		logger:         logger.With().Str("service", "assignment").Logger(),
	}
}

// Create validates the request and persists a new assignment for a crew member.
func (s *AssignmentService) Create(
	ctx context.Context,
	crewMemberID uuid.UUID,
	tenantID uuid.UUID,
	req CreateAssignmentRequest,
) (*domain.CrewAssignment, error) {
	req.Role = strings.TrimSpace(req.Role)
	req.StartDate = strings.TrimSpace(req.StartDate)
	req.EndDate = strings.TrimSpace(req.EndDate)
	req.Status = strings.TrimSpace(req.Status)
	req.Notes = strings.TrimSpace(req.Notes)
	if req.ProjectID == uuid.Nil || !utf8.ValidString(req.Role+req.Notes) || utf8.RuneCountInString(req.Role) > 100 || utf8.RuneCountInString(req.Notes) > 5000 || strings.ContainsRune(req.Role+req.Notes, '\x00') || math.IsNaN(req.HoursPlanned) || math.IsInf(req.HoursPlanned, 0) || req.HoursPlanned < 0 || req.HoursPlanned > 100000 {
		return nil, domain.ErrInvalidAssignment
	}
	var start, end time.Time
	var err error
	if req.StartDate != "" {
		start, err = time.Parse("2006-01-02", req.StartDate)
		if err != nil {
			return nil, domain.ErrInvalidAssignment
		}
	}
	if req.EndDate != "" {
		end, err = time.Parse("2006-01-02", req.EndDate)
		if err != nil {
			return nil, domain.ErrInvalidAssignment
		}
	}
	if !start.IsZero() && !end.IsZero() && end.Before(start) {
		return nil, domain.ErrInvalidAssignment
	}
	// Verify that the crew member exists.
	member, err := s.memberRepo.GetByID(ctx, crewMemberID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("create assignment – member: %w", err)
	}
	if !member.IsActive {
		return nil, domain.ErrCrewMemberInactive
	}

	status := req.Status
	if status == "" {
		status = domain.AssignmentStatusPlanned
	}
	if !validAssignmentStatus(status) {
		return nil, domain.ErrInvalidAssignment
	}

	assignment := &domain.CrewAssignment{
		ID:           req.ID,
		CrewMemberID: crewMemberID,
		ProjectID:    req.ProjectID,
		TenantID:     tenantID,
		Role:         req.Role,
		StartDate:    req.StartDate,
		EndDate:      req.EndDate,
		HoursPlanned: req.HoursPlanned,
		HoursActual:  0,
		Status:       status,
		Notes:        req.Notes,
		CreatedAt:    time.Now(),
		Notice:       domain.NoticeNew,
	}
	if assignment.ID == uuid.Nil {
		assignment.ID = uuid.New()
	}
	if (req.StartsAt == nil) != (req.EndsAt == nil) {
		return nil, domain.ErrAssignmentTimes
	}
	if req.StartsAt != nil {
		if err := assignment.SetTimes(*req.StartsAt, *req.EndsAt, req.Place); err != nil {
			return nil, err
		}
	}
	if member.UserID != nil {
		assignment.ProjectName = s.projectName(ctx, req.Authorization, tenantID, req.ProjectID)
	}

	if err := s.assignmentRepo.Create(ctx, assignment, req.AllowOverlap); err != nil {
		if errors.Is(err, domain.ErrMemberBusy) || errors.Is(err, domain.ErrMemberBusyDay) {
			return nil, err
		}
		s.logger.Error().Err(err).
			Str("crew_member_id", crewMemberID.String()).
			Str("project_id", req.ProjectID.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to create assignment")
		return nil, fmt.Errorf("create assignment: %w", err)
	}

	s.logger.Info().
		Str("assignment_id", assignment.ID.String()).
		Str("crew_member_id", crewMemberID.String()).
		Str("tenant_id", tenantID.String()).
		Msg("assignment created")
	s.announce()

	return assignment, nil
}

// MoveAssignmentRequest is the new exact time and place of an assignment.
type MoveAssignmentRequest struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Place    string    `json:"place"`
}

// Move changes time and place; the person has to agree again.
func (s *AssignmentService) Move(ctx context.Context, id, crewMemberID, tenantID uuid.UUID, req MoveAssignmentRequest) (*domain.CrewAssignment, error) {
	assignment, err := s.assignmentRepo.Move(ctx, tenantID, id, func(assignment *domain.CrewAssignment) error {
		if assignment.CrewMemberID != crewMemberID {
			return domain.ErrAssignmentNotFound
		}
		return assignment.Move(req.StartsAt, req.EndsAt, req.Place)
	})
	if err == nil {
		s.announce()
	}
	return assignment, err
}

// FreeMember is an active person and whether something speaks against a period.
type FreeMember struct {
	ID     uuid.UUID  `json:"id"`
	UserID *uuid.UUID `json:"user_id"`
	Name   string     `json:"name"`
	Role   string     `json:"role"`
	Skills []string   `json:"skills"`
	Busy   string     `json:"busy"` // empty: free
}

// Free lists all active people with their state in a period, free ones first.
func (s *AssignmentService) Free(ctx context.Context, tenantID uuid.UUID, from, until time.Time, exceptProject *uuid.UUID) ([]FreeMember, error) {
	if !until.After(from) || until.Sub(from) > 366*24*time.Hour {
		return nil, domain.ErrAssignmentTimes
	}
	members, err := s.memberRepo.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	busy, err := s.assignmentRepo.Busy(ctx, tenantID, from, until, exceptProject)
	if err != nil {
		return nil, err
	}
	result := []FreeMember{}
	for _, m := range members {
		if m.IsActive {
			result = append(result, FreeMember{ID: m.ID, UserID: m.UserID, Name: strings.TrimSpace(m.FirstName + " " + m.LastName), Role: m.Role, Skills: append([]string{}, m.Skills...), Busy: busy[m.ID]})
		}
	}
	slices.SortStableFunc(result, func(a, b FreeMember) int { return cmp.Compare(min(len(a.Busy), 1), min(len(b.Busy), 1)) })
	return result, nil
}

// ChangeStatus moves an assignment of the given member to the next status. A pending
// booking request is withdrawn, since its answer would no longer fit.
func (s *AssignmentService) ChangeStatus(ctx context.Context, id, crewMemberID, tenantID uuid.UUID, status string) (*domain.CrewAssignment, error) {
	assignment, err := s.assignmentRepo.Modify(ctx, tenantID, id, func(assignment *domain.CrewAssignment) (string, error) {
		if assignment.CrewMemberID != crewMemberID {
			return "", domain.ErrAssignmentNotFound
		}
		return domain.BookingStatusWithdrawn, assignment.ChangeStatus(status)
	})
	if err == nil {
		s.announce()
	}
	return assignment, err
}

// Own returns the crew member linked to the signed-in account, or nil.
func (s *AssignmentService) Own(ctx context.Context, tenantID, userID uuid.UUID) (*domain.CrewMember, error) {
	return s.memberRepo.GetByUserID(ctx, tenantID, userID)
}

// ListOwn returns only the assignments of the signed-in crew member.
func (s *AssignmentService) ListOwn(ctx context.Context, tenantID, userID uuid.UUID) ([]*domain.CrewAssignment, error) {
	member, err := s.Own(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if member == nil {
		return nil, domain.ErrAccountNotLinked
	}
	return s.ListByMember(ctx, member.ID, tenantID)
}

// AnswerAssignmentRequest is the answer of the assigned person.
type AnswerAssignmentRequest struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// AnswerOwn accepts or declines an assignment of the signed-in crew member.
func (s *AssignmentService) AnswerOwn(ctx context.Context, tenantID, id uuid.UUID, actor domain.Actor, req AnswerAssignmentRequest) (*domain.CrewAssignment, error) {
	member, err := s.Own(ctx, tenantID, actor.ID)
	if err != nil {
		return nil, err
	}
	if member == nil {
		return nil, domain.ErrAccountNotLinked
	}
	if !member.IsActive {
		return nil, domain.ErrCrewMemberInactive
	}
	return s.assignmentRepo.Modify(ctx, tenantID, id, func(assignment *domain.CrewAssignment) (string, error) {
		return req.Status, assignment.Answer(member.ID, req.Status, req.Message, actor, time.Now())
	})
}

// ListByMember returns all assignments for a specific crew member.
func (s *AssignmentService) ListByMember(
	ctx context.Context,
	crewMemberID uuid.UUID,
	tenantID uuid.UUID,
) ([]*domain.CrewAssignment, error) {
	assignments, err := s.assignmentRepo.ListByMember(ctx, crewMemberID, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("crew_member_id", crewMemberID.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to list assignments for member")
		return nil, fmt.Errorf("list assignments by member: %w", err)
	}
	return assignments, nil
}

// ListAll returns the assignments of a tenant, optionally filtered by project, member and period.
func (s *AssignmentService) ListAll(ctx context.Context, tenantID uuid.UUID, filter domain.AssignmentFilter) ([]*domain.CrewAssignment, error) {
	for _, day := range []string{filter.From, filter.To} {
		if _, err := time.Parse("2006-01-02", day); day != "" && err != nil {
			return nil, domain.ErrInvalidDateFormat
		}
	}
	return s.assignmentRepo.ListAll(ctx, tenantID, filter)
}
