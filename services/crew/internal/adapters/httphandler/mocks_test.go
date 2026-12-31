package httphandler_test

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// --- Mock CrewMember Repository ---

type mockCrewMemberRepo struct {
	members map[uuid.UUID]*domain.CrewMember
}

// --- Mock Booking Request Repository ---

type mockBookingRequestRepo struct {
	requests       map[string]*domain.CrewBookingRequest
	assignmentRepo *mockAssignmentRepo
}

func newMockBookingRequestRepo(assignments *mockAssignmentRepo) *mockBookingRequestRepo {
	return &mockBookingRequestRepo{requests: make(map[string]*domain.CrewBookingRequest), assignmentRepo: assignments}
}

func bookingHashKey(hash []byte) string { return hex.EncodeToString(hash) }

func cloneBookingRequest(source *domain.CrewBookingRequest) *domain.CrewBookingRequest {
	copy := *source
	return &copy
}

func (m *mockBookingRequestRepo) Create(_ context.Context, request *domain.CrewBookingRequest, tokenHash []byte) error {
	for _, existing := range m.requests {
		if existing.TenantID == request.TenantID && existing.AssignmentID == request.AssignmentID && existing.Status == domain.BookingStatusPending {
			return domain.ErrBookingAlreadyPending
		}
	}
	m.requests[bookingHashKey(tokenHash)] = cloneBookingRequest(request)
	return nil
}

func (m *mockBookingRequestRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.CrewBookingRequest, error) {
	result := make([]*domain.CrewBookingRequest, 0)
	for _, request := range m.requests {
		if request.TenantID == tenantID {
			result = append(result, cloneBookingRequest(request))
		}
	}
	return result, nil
}

func (m *mockBookingRequestRepo) GetByTokenHash(_ context.Context, tokenHash []byte) (*domain.CrewBookingRequest, error) {
	request, ok := m.requests[bookingHashKey(tokenHash)]
	if !ok {
		return nil, domain.ErrBookingRequestNotFound
	}
	return cloneBookingRequest(request), nil
}

func (m *mockBookingRequestRepo) Respond(_ context.Context, tokenHash []byte, status, message string, respondedAt time.Time) (*domain.CrewBookingRequest, error) {
	key := bookingHashKey(tokenHash)
	request, ok := m.requests[key]
	if !ok {
		return nil, domain.ErrBookingRequestNotFound
	}
	if request.Status != domain.BookingStatusPending {
		if request.Status == status && request.ResponseMessage == message {
			return cloneBookingRequest(request), nil
		}
		return nil, domain.ErrBookingAlreadyAnswered
	}
	if !respondedAt.Before(request.ExpiresAt) {
		return nil, domain.ErrBookingRequestExpired
	}
	request.Status, request.ResponseMessage, request.RespondedAt = status, message, &respondedAt
	if assignment := m.assignmentRepo.assignments[request.AssignmentID]; assignment != nil {
		if status == domain.BookingStatusAccepted {
			assignment.Status = domain.AssignmentStatusConfirmed
		} else if status == domain.BookingStatusDeclined {
			assignment.Status = domain.AssignmentStatusCancelled
		}
	}
	return cloneBookingRequest(request), nil
}

func newMockCrewMemberRepo() *mockCrewMemberRepo {
	return &mockCrewMemberRepo{members: make(map[uuid.UUID]*domain.CrewMember)}
}

func (m *mockCrewMemberRepo) Create(_ context.Context, member *domain.CrewMember) error {
	m.members[member.ID] = member
	return nil
}

func (m *mockCrewMemberRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.CrewMember, error) {
	if member, ok := m.members[id]; ok && member.TenantID == tenantID {
		return member, nil
	}
	return nil, domain.ErrCrewMemberNotFound
}

func (m *mockCrewMemberRepo) GetByUserID(_ context.Context, tenantID, userID uuid.UUID) (*domain.CrewMember, error) {
	for _, member := range m.members {
		if member.TenantID == tenantID && member.UserID != nil && *member.UserID == userID {
			return member, nil
		}
	}
	return nil, nil
}

func (m *mockCrewMemberRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.CrewMember, error) {
	var result []*domain.CrewMember
	for _, member := range m.members {
		if member.TenantID == tenantID {
			result = append(result, member)
		}
	}
	return result, nil
}

func (m *mockCrewMemberRepo) Update(_ context.Context, member *domain.CrewMember) error {
	if _, ok := m.members[member.ID]; !ok {
		return domain.ErrCrewMemberNotFound
	}
	m.members[member.ID] = member
	return nil
}

func (m *mockCrewMemberRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	if member, ok := m.members[id]; ok && member.TenantID == tenantID {
		delete(m.members, id)
		return nil
	}
	return domain.ErrCrewMemberNotFound
}

// --- Mock Assignment Repository ---

type mockAssignmentRepo struct {
	assignments map[uuid.UUID]*domain.CrewAssignment
}

func newMockAssignmentRepo() *mockAssignmentRepo {
	return &mockAssignmentRepo{assignments: make(map[uuid.UUID]*domain.CrewAssignment)}
}

func (m *mockAssignmentRepo) Create(_ context.Context, a *domain.CrewAssignment, _ bool) error {
	m.assignments[a.ID] = a
	return nil
}

func (m *mockAssignmentRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.CrewAssignment, error) {
	if assignment, ok := m.assignments[id]; ok && assignment.TenantID == tenantID {
		return assignment, nil
	}
	return nil, domain.ErrAssignmentNotFound
}

func (m *mockAssignmentRepo) ListByMember(_ context.Context, crewMemberID, tenantID uuid.UUID) ([]*domain.CrewAssignment, error) {
	var result []*domain.CrewAssignment
	for _, a := range m.assignments {
		if a.CrewMemberID == crewMemberID && a.TenantID == tenantID {
			result = append(result, a)
		}
	}
	return result, nil
}

func (m *mockAssignmentRepo) ListAll(_ context.Context, tenantID uuid.UUID, filter domain.AssignmentFilter) ([]*domain.CrewAssignment, error) {
	var result []*domain.CrewAssignment
	for _, a := range m.assignments {
		if a.TenantID == tenantID && (filter.ProjectID == nil || a.ProjectID == *filter.ProjectID) {
			result = append(result, a)
		}
	}
	return result, nil
}

func (m *mockAssignmentRepo) Modify(ctx context.Context, tenantID, id uuid.UUID, apply func(*domain.CrewAssignment) (string, error)) (*domain.CrewAssignment, error) {
	a, err := m.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	_, err = apply(a)
	return a, err
}

func (m *mockAssignmentRepo) Move(ctx context.Context, tenantID, id uuid.UUID, apply func(*domain.CrewAssignment) error) (*domain.CrewAssignment, error) {
	a, err := m.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	return a, apply(a)
}

func (m *mockAssignmentRepo) Busy(context.Context, uuid.UUID, time.Time, time.Time, *uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, nil
}

// --- Mock Qualification Repository ---

type mockQualificationRepo struct {
	qualifications map[uuid.UUID]*domain.CrewQualification
}

func newMockQualificationRepo() *mockQualificationRepo {
	return &mockQualificationRepo{qualifications: make(map[uuid.UUID]*domain.CrewQualification)}
}

func (m *mockQualificationRepo) Create(_ context.Context, q *domain.CrewQualification) error {
	m.qualifications[q.ID] = q
	return nil
}

func (m *mockQualificationRepo) ListByMember(_ context.Context, crewMemberID, tenantID uuid.UUID) ([]*domain.CrewQualification, error) {
	var result []*domain.CrewQualification
	for _, q := range m.qualifications {
		if q.CrewMemberID == crewMemberID && q.TenantID == tenantID {
			result = append(result, q)
		}
	}
	return result, nil
}

func (m *mockQualificationRepo) Delete(_ context.Context, id, crewMemberID, tenantID uuid.UUID) error {
	if q, ok := m.qualifications[id]; ok && q.CrewMemberID == crewMemberID && q.TenantID == tenantID {
		delete(m.qualifications, id)
		return nil
	}
	return domain.ErrQualificationNotFound
}

// --- Mock TimeEntry Repository ---

type mockTimeEntryRepo struct {
	entries map[uuid.UUID]*domain.TimeEntry
}

func newMockTimeEntryRepo() *mockTimeEntryRepo {
	return &mockTimeEntryRepo{entries: make(map[uuid.UUID]*domain.TimeEntry)}
}

func (m *mockTimeEntryRepo) Add(_ context.Context, e *domain.TimeEntry, _ domain.TimeEntryChange) error {
	m.entries[e.ID] = e
	return nil
}

func (m *mockTimeEntryRepo) Modify(ctx context.Context, tenantID, id uuid.UUID, _ domain.TimeEntryChange, apply func(*domain.TimeEntry) error) (*domain.TimeEntry, error) {
	e, err := m.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	return e, apply(e)
}

func (m *mockTimeEntryRepo) GetByID(_ context.Context, tenantID, id uuid.UUID) (*domain.TimeEntry, error) {
	if e, ok := m.entries[id]; ok && e.TenantID == tenantID {
		return e, nil
	}
	return nil, domain.ErrTimeEntryNotFound
}

func (m *mockTimeEntryRepo) GetActiveByMember(_ context.Context, crewMemberID, tenantID uuid.UUID) (*domain.TimeEntry, error) {
	for _, e := range m.entries {
		if e.CrewMemberID == crewMemberID && e.TenantID == tenantID && e.Status == domain.TimeEntryStatusActive {
			return e, nil
		}
	}
	return nil, nil
}

func (m *mockTimeEntryRepo) List(_ context.Context, tenantID uuid.UUID, _ domain.TimeEntryFilter) ([]*domain.TimeEntry, error) {
	var result []*domain.TimeEntry
	for _, e := range m.entries {
		if e.TenantID == tenantID {
			result = append(result, e)
		}
	}
	return result, nil
}

func (m *mockTimeEntryRepo) ListEvents(context.Context, uuid.UUID, uuid.UUID) ([]*domain.TimeEntryEvent, error) {
	return nil, nil
}

// knownProjects ist ein Projekt-Dienst mit festen Projekten.
type knownProjects map[uuid.UUID]string

func (p knownProjects) Name(_ context.Context, _ string, _, id uuid.UUID) (string, error) {
	if name, ok := p[id]; ok {
		return name, nil
	}
	return "", domain.ErrTimeProjectNotFound
}

// --- Mock Availability Repository ---

type mockAvailabilityRepo struct {
	entries map[uuid.UUID]*domain.CrewAvailability
}

func newMockAvailabilityRepo() *mockAvailabilityRepo {
	return &mockAvailabilityRepo{entries: make(map[uuid.UUID]*domain.CrewAvailability)}
}

func (m *mockAvailabilityRepo) Upsert(_ context.Context, a *domain.CrewAvailability) error {
	m.entries[a.ID] = a
	return nil
}

func (m *mockAvailabilityRepo) ListByMember(_ context.Context, crewMemberID, tenantID uuid.UUID, _, _ string) ([]*domain.CrewAvailability, error) {
	var result []*domain.CrewAvailability
	for _, a := range m.entries {
		if a.CrewMemberID == crewMemberID && a.TenantID == tenantID {
			result = append(result, a)
		}
	}
	return result, nil
}

func (m *mockAvailabilityRepo) ListAll(_ context.Context, tenantID uuid.UUID, _, _ string) ([]*domain.CrewAvailability, error) {
	var result []*domain.CrewAvailability
	for _, a := range m.entries {
		if a.TenantID == tenantID {
			result = append(result, a)
		}
	}
	return result, nil
}

// --- Mock AvailabilityBlock Repository ---

type mockAvailabilityBlockRepo struct {
	blocks map[uuid.UUID]*domain.AvailabilityBlock
}

func newMockAvailabilityBlockRepo() *mockAvailabilityBlockRepo {
	return &mockAvailabilityBlockRepo{blocks: make(map[uuid.UUID]*domain.AvailabilityBlock)}
}

func (m *mockAvailabilityBlockRepo) Create(_ context.Context, b *domain.AvailabilityBlock) error {
	m.blocks[b.ID] = b
	return nil
}

func (m *mockAvailabilityBlockRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.AvailabilityBlock, error) {
	if b, ok := m.blocks[id]; ok && b.TenantID == tenantID {
		return b, nil
	}
	return nil, domain.ErrAvailabilityBlockNotFound
}

func (m *mockAvailabilityBlockRepo) ListByCrewMember(_ context.Context, crewMemberID, tenantID uuid.UUID, _, _ string) ([]*domain.AvailabilityBlock, error) {
	var result []*domain.AvailabilityBlock
	for _, b := range m.blocks {
		if b.CrewMemberID == crewMemberID && b.TenantID == tenantID {
			result = append(result, b)
		}
	}
	return result, nil
}

func (m *mockAvailabilityBlockRepo) ListByDateRange(_ context.Context, tenantID uuid.UUID, _, _ string) ([]*domain.AvailabilityBlock, error) {
	var result []*domain.AvailabilityBlock
	for _, b := range m.blocks {
		if b.TenantID == tenantID {
			result = append(result, b)
		}
	}
	return result, nil
}

func (m *mockAvailabilityBlockRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	if b, ok := m.blocks[id]; ok && b.TenantID == tenantID {
		delete(m.blocks, id)
		return nil
	}
	return domain.ErrAvailabilityBlockNotFound
}

// --- Mock SkillMatch Repository ---

type mockSkillMatchRepo struct {
	rows        []domain.SkillMatchRow
	blockedIDs  map[uuid.UUID]bool
	assignedIDs map[uuid.UUID]bool
}

func newMockSkillMatchRepo() *mockSkillMatchRepo {
	return &mockSkillMatchRepo{
		blockedIDs:  make(map[uuid.UUID]bool),
		assignedIDs: make(map[uuid.UUID]bool),
	}
}

func (m *mockSkillMatchRepo) FindBySkill(_ context.Context, _ uuid.UUID, _ string) ([]domain.SkillMatchRow, error) {
	return m.rows, nil
}

func (m *mockSkillMatchRepo) BlockedMemberIDs(_ context.Context, _ uuid.UUID, _, _ string) (map[uuid.UUID]bool, error) {
	return m.blockedIDs, nil
}

func (m *mockSkillMatchRepo) AssignedMemberIDs(_ context.Context, _ uuid.UUID, _, _ string, _ *uuid.UUID) (map[uuid.UUID]bool, error) {
	return m.assignedIDs, nil
}
