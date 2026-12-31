package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Repository ports (driven / secondary adapters)
// ---------------------------------------------------------------------------

// CrewMemberRepository defines persistence operations for CrewMember aggregates.
type CrewMemberRepository interface {
	Create(ctx context.Context, member *CrewMember) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*CrewMember, error)
	// GetByUserID liefert nil, wenn das Benutzerkonto keinem Crew-Mitglied zugeordnet ist.
	GetByUserID(ctx context.Context, tenantID, userID uuid.UUID) (*CrewMember, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*CrewMember, error)
	Update(ctx context.Context, member *CrewMember) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}

// AssignmentRepository defines persistence operations for CrewAssignment aggregates.
type AssignmentRepository interface {
	// Create liefert ErrMemberBusy, wenn sich genaue Zeiten überschneiden, und
	// ErrMemberBusyDay, wenn ein ganzer Tag beteiligt ist; das lässt allowOverlap zu.
	// Dieselbe ID ein zweites Mal ändert nichts.
	Create(ctx context.Context, assignment *CrewAssignment, allowOverlap bool) error
	// Move verlegt einen Einsatz mit genauer Zeit, mit derselben Prüfung wie Create.
	Move(ctx context.Context, tenantID, id uuid.UUID, apply func(*CrewAssignment) error) (*CrewAssignment, error)
	// Busy nennt je Person, warum sie im Zeitraum nicht frei ist.
	Busy(ctx context.Context, tenantID uuid.UUID, from, until time.Time, exceptProject *uuid.UUID) (map[uuid.UUID]string, error)
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*CrewAssignment, error)
	ListByMember(ctx context.Context, crewMemberID uuid.UUID, tenantID uuid.UUID) ([]*CrewAssignment, error)
	ListAll(ctx context.Context, tenantID uuid.UUID, filter AssignmentFilter) ([]*CrewAssignment, error)
	// Modify sperrt den Einsatz und wendet apply an. Ein zurückgegebener Anfragestatus
	// beendet in derselben Transaktion die offene Buchungsanfrage dieses Einsatzes.
	Modify(ctx context.Context, tenantID, id uuid.UUID, apply func(*CrewAssignment) (bookingStatus string, err error)) (*CrewAssignment, error)
}

// BookingRequestRepository persists invitations without exposing response token digests.
type BookingRequestRepository interface {
	Create(ctx context.Context, request *CrewBookingRequest, tokenHash []byte) error
	List(ctx context.Context, tenantID uuid.UUID) ([]*CrewBookingRequest, error)
	GetByTokenHash(ctx context.Context, tokenHash []byte) (*CrewBookingRequest, error)
	Respond(ctx context.Context, tokenHash []byte, status, message string, respondedAt time.Time) (*CrewBookingRequest, error)
}

// QualificationRepository defines persistence operations for CrewQualification aggregates.
type QualificationRepository interface {
	Create(ctx context.Context, qualification *CrewQualification) error
	Delete(ctx context.Context, id, crewMemberID, tenantID uuid.UUID) error
	ListByMember(ctx context.Context, crewMemberID uuid.UUID, tenantID uuid.UUID) ([]*CrewQualification, error)
}

// AvailabilityRepository defines persistence operations for CrewAvailability aggregates.
type AvailabilityRepository interface {
	Upsert(ctx context.Context, availability *CrewAvailability) error
	ListByMember(ctx context.Context, crewMemberID uuid.UUID, tenantID uuid.UUID, from string, to string) ([]*CrewAvailability, error)
	ListAll(ctx context.Context, tenantID uuid.UUID, from string, to string) ([]*CrewAvailability, error)
}

// AvailabilityBlockRepository defines persistence operations for AvailabilityBlock aggregates.
type AvailabilityBlockRepository interface {
	// Create liefert ErrBlockConflict, wenn sich die Abwesenheit mit einer vorhandenen überschneidet.
	Create(ctx context.Context, block *AvailabilityBlock) error
	GetByID(ctx context.Context, id, tenantID uuid.UUID) (*AvailabilityBlock, error)
	ListByCrewMember(ctx context.Context, crewMemberID, tenantID uuid.UUID, from, to string) ([]*AvailabilityBlock, error)
	ListByDateRange(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*AvailabilityBlock, error)
	Delete(ctx context.Context, id, tenantID uuid.UUID) error
}

// SkillMatchRepository defines queries for the skill-matching use case.
type SkillMatchRepository interface {
	// FindBySkill returns active crew members whose skills array contains the
	// given skill (case-insensitive). Returns the member ID, full name, and
	// whether the match is exact (true) or partial/ILIKE (false).
	FindBySkill(ctx context.Context, tenantID uuid.UUID, skill string) ([]SkillMatchRow, error)

	// BlockedMemberIDs returns the set of crew member IDs that have an
	// overlapping availability block within the given date range.
	BlockedMemberIDs(ctx context.Context, tenantID uuid.UUID, from, to string) (map[uuid.UUID]bool, error)

	// AssignedMemberIDs returns the set of crew member IDs that already have
	// a non-cancelled assignment overlapping the given date range, optionally
	// excluding a specific project.
	AssignedMemberIDs(ctx context.Context, tenantID uuid.UUID, from, to string, excludeProjectID *uuid.UUID) (map[uuid.UUID]bool, error)
}

// SkillMatchRow is a lightweight projection returned by SkillMatchRepository.FindBySkill.
type SkillMatchRow struct {
	CrewMemberID uuid.UUID
	FirstName    string
	LastName     string
	ExactMatch   bool
}
