package domain

import (
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Assignment Status constants
// ---------------------------------------------------------------------------

const (
	AssignmentStatusPlanned   = "planned"
	AssignmentStatusConfirmed = "confirmed"
	AssignmentStatusActive    = "active"
	AssignmentStatusCompleted = "completed"
	AssignmentStatusCancelled = "cancelled"
)

const (
	BookingStatusPending     = "pending"
	BookingStatusAccepted    = "accepted"
	BookingStatusDeclined    = "declined"
	BookingStatusAlternative = "alternative"
	BookingStatusExpired     = "expired"
	BookingStatusWithdrawn   = "withdrawn"
)

// ---------------------------------------------------------------------------
// Domain models
// ---------------------------------------------------------------------------

// CrewMember represents a staff member who can be assigned to projects.
type CrewMember struct {
	ID         uuid.UUID `json:"id"`
	TenantID   uuid.UUID `json:"tenant_id"`
	FirstName  string    `json:"first_name"`
	LastName   string    `json:"last_name"`
	Email      string    `json:"email,omitempty"`
	Phone      string    `json:"phone,omitempty"`
	Role       string    `json:"role"`
	Skills     []string  `json:"skills"`
	HourlyRate int64     `json:"hourly_rate"`
	IsActive   bool      `json:"is_active"`
	Notes      string    `json:"notes,omitempty"`
	// UserID ist das verknüpfte Benutzerkonto; es ändert sich nur über AccountRepository.
	UserID    *uuid.UUID `json:"user_id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// ---------------------------------------------------------------------------
// Skill-matching types
// ---------------------------------------------------------------------------

// SkillRequirement describes one required skill and how many crew members are needed.
type SkillRequirement struct {
	Skill string `json:"skill"`
	Count int    `json:"count"`
}

// SkillMatchCandidate represents a single crew member matched against a skill.
type SkillMatchCandidate struct {
	CrewMemberID uuid.UUID `json:"crew_member_id"`
	Name         string    `json:"name"`
	Score        float64   `json:"score"`
	Available    bool      `json:"available"`
}

// SkillMatchResult groups all matched candidates for one required skill.
type SkillMatchResult struct {
	Skill    string                `json:"skill"`
	Required int                   `json:"required"`
	Matched  []SkillMatchCandidate `json:"matched"`
}

// SkillMatchResponse is the top-level response for the match-skills endpoint.
type SkillMatchResponse struct {
	Matches         []SkillMatchResult `json:"matches"`
	UnmatchedSkills []string           `json:"unmatched_skills"`
}

// CrewAssignment represents a crew member's assignment to a project.
type CrewAssignment struct {
	ID           uuid.UUID `json:"id"`
	CrewMemberID uuid.UUID `json:"crew_member_id"`
	ProjectID    uuid.UUID `json:"project_id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	Role         string    `json:"role,omitempty"`
	StartDate    string    `json:"start_date,omitempty"`
	EndDate      string    `json:"end_date,omitempty"`
	// Mit genauer Zeit ist die Person in diesem Zeitraum fest vergeben; StartDate und
	// EndDate sind dann die berührten Kalendertage.
	StartsAt     *time.Time `json:"starts_at,omitempty"`
	EndsAt       *time.Time `json:"ends_at,omitempty"`
	Place        string     `json:"place,omitempty"`
	HoursPlanned float64    `json:"hours_planned"`
	HoursActual  float64    `json:"hours_actual"`
	Status       string     `json:"status"`
	Notes        string     `json:"notes,omitempty"`
	// Für Hinweise an die Person: Name des Projekts beim Einteilen und offener Vermerk.
	ProjectName string `json:"-"`
	Notice      string `json:"-"`
	// Antwort des angemeldeten Crew-Mitglieds; Antworten über den Link stehen in der Buchungsanfrage.
	RespondedAt     *time.Time `json:"responded_at,omitempty"`
	RespondedBy     *uuid.UUID `json:"responded_by,omitempty"`
	ResponseMessage string     `json:"response_message,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

// CrewBookingRequest is an invitation for one assignment. The raw response
// token is never persisted; infrastructure stores only its SHA-256 digest.
type CrewBookingRequest struct {
	ID              uuid.UUID  `json:"id"`
	AssignmentID    uuid.UUID  `json:"assignment_id"`
	CrewMemberID    uuid.UUID  `json:"crew_member_id"`
	ProjectID       uuid.UUID  `json:"project_id"`
	TenantID        uuid.UUID  `json:"tenant_id,omitempty"`
	CrewMemberName  string     `json:"crew_member_name"`
	CrewMemberEmail string     `json:"crew_member_email,omitempty"`
	ProjectName     string     `json:"project_name"`
	StartDate       string     `json:"start_date,omitempty"`
	EndDate         string     `json:"end_date,omitempty"`
	Role            string     `json:"role,omitempty"`
	Location        string     `json:"location,omitempty"`
	Message         string     `json:"message,omitempty"`
	Status          string     `json:"status"`
	ResponseMessage string     `json:"response_message,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	RespondedAt     *time.Time `json:"responded_at,omitempty"`
	ExpiresAt       time.Time  `json:"expires_at"`
}

// CrewQualification represents a qualification or certification held by a crew member.
type CrewQualification struct {
	ID                uuid.UUID `json:"id"`
	CrewMemberID      uuid.UUID `json:"crew_member_id"`
	TenantID          uuid.UUID `json:"tenant_id"`
	Name              string    `json:"name"`
	IssuedAt          string    `json:"issued_at,omitempty"`
	ExpiresAt         string    `json:"expires_at,omitempty"`
	CertificateNumber string    `json:"certificate_number,omitempty"`
	Notes             string    `json:"notes,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

// ---------------------------------------------------------------------------
// Availability Status constants
// ---------------------------------------------------------------------------

const (
	AvailabilityStatusAvailable   = "available"
	AvailabilityStatusUnavailable = "unavailable"
	AvailabilityStatusOnRequest   = "on_request"
)

// CrewAvailability represents a crew member's availability for a specific date.
type CrewAvailability struct {
	ID           uuid.UUID `json:"id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	CrewMemberID uuid.UUID `json:"crew_member_id"`
	Date         string    `json:"date"`
	Status       string    `json:"status"`
	Note         string    `json:"note,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// ---------------------------------------------------------------------------
// Availability Block types
// ---------------------------------------------------------------------------

const (
	BlockTypeVacation = "vacation"
	BlockTypeSick     = "sick"
	BlockTypeTraining = "training"
	BlockTypeBlocked  = "blocked"
	BlockTypeOther    = "other"
)

// AvailabilityBlock represents a date-range block during which a crew member
// is unavailable (vacation, sick leave, training, etc.).
type AvailabilityBlock struct {
	ID           uuid.UUID `json:"id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	CrewMemberID uuid.UUID `json:"crew_member_id"`
	BlockType    string    `json:"block_type"`
	StartDate    string    `json:"start_date"`
	EndDate      string    `json:"end_date"`
	Notes        string    `json:"notes,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
