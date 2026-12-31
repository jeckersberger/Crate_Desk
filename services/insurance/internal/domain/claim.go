package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	StatusReported       = "reported"
	StatusAssessed       = "assessed"
	StatusDocumented     = "documented"
	StatusRepairApproved = "repair_approved"
	StatusClaimSubmitted = "claim_submitted"
	StatusClaimApproved  = "claim_approved"
	StatusClosed         = "closed"
	StatusRejected       = "rejected"
)

// validClaimTransitions is the only place that defines the claim workflow.
// A rejected claim can be taken up again (objection) and then runs through the assessment once more.
var validClaimTransitions = map[string][]string{
	StatusReported:       {StatusAssessed, StatusRejected},
	StatusAssessed:       {StatusDocumented, StatusRejected},
	StatusDocumented:     {StatusRepairApproved, StatusRejected},
	StatusRepairApproved: {StatusClaimSubmitted, StatusRejected},
	StatusClaimSubmitted: {StatusClaimApproved, StatusRejected},
	StatusClaimApproved:  {StatusClosed},
	StatusRejected:       {StatusAssessed},
}

// ValidClaimStatuses lists all valid claim statuses.
var ValidClaimStatuses = map[string]bool{
	StatusReported: true, StatusAssessed: true, StatusDocumented: true, StatusRepairApproved: true,
	StatusClaimSubmitted: true, StatusClaimApproved: true, StatusClosed: true, StatusRejected: true,
}

// DamageTypes lists the kinds of damage a user can choose.
var DamageTypes = map[string]bool{
	"damage": true, "theft": true, "loss": true, "accident": true,
	"water_damage": true, "fire": true, "other": true,
}

// ValidateClaimTransition checks if a status transition is allowed.
func ValidateClaimTransition(from, to string) bool {
	for _, status := range validClaimTransitions[from] {
		if status == to {
			return true
		}
	}
	return false
}

// InsuranceClaim holds one damage case. Amounts are cents; names are those at the time of assignment.
type InsuranceClaim struct {
	ID              uuid.UUID  `json:"id"`
	PolicyID        uuid.UUID  `json:"policy_id"`
	TenantID        uuid.UUID  `json:"tenant_id"`
	EquipmentID     *uuid.UUID `json:"equipment_id,omitempty"`
	EquipmentName   string     `json:"equipment_name"`
	ProjectID       *uuid.UUID `json:"project_id,omitempty"`
	ProjectName     string     `json:"project_name"`
	ClaimNumber     string     `json:"claim_number"`
	Description     string     `json:"description"`
	DamageType      string     `json:"damage_type"`
	DamageAmount    int64      `json:"damage_amount"`
	ClaimAmount     int64      `json:"claim_amount"`
	ApprovedAmount  *int64     `json:"approved_amount,omitempty"`
	PaidAmount      *int64     `json:"paid_amount,omitempty"`
	Status          string     `json:"status"`
	IncidentDate    *string    `json:"incident_date,omitempty"`
	FiledAt         time.Time  `json:"filed_at"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	Notes           string     `json:"notes"`
	InsurerNotes    string     `json:"insurer_notes"`
	RejectionReason string     `json:"rejection_reason"`
	CreatedBy       *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// ClaimEvent is one entry of the status history.
type ClaimEvent struct {
	ID             uuid.UUID  `json:"id"`
	ClaimID        uuid.UUID  `json:"claim_id"`
	TenantID       uuid.UUID  `json:"tenant_id"`
	FromStatus     string     `json:"from_status"`
	ToStatus       string     `json:"to_status"`
	Amount         *int64     `json:"amount,omitempty"`
	Notes          string     `json:"notes"`
	ChangedBy      *uuid.UUID `json:"changed_by,omitempty"`
	ChangedByEmail string     `json:"changed_by_email"`
	ChangedAt      time.Time  `json:"changed_at"`
}

// Finished reports whether the claim data is final.
func (c *InsuranceClaim) Finished() bool {
	return c.Status == StatusClosed || c.Status == StatusRejected
}

// Validate normalizes text and checks all rules that do not need the database. today is YYYY-MM-DD.
func (c *InsuranceClaim) Validate(today string) error {
	c.ClaimNumber, c.Description = strings.TrimSpace(c.ClaimNumber), strings.TrimSpace(c.Description)
	c.Notes, c.InsurerNotes = strings.TrimSpace(c.Notes), strings.TrimSpace(c.InsurerNotes)
	c.IncidentDate = emptyToNil(c.IncidentDate)
	if c.Description == "" {
		return Invalid("Beschreibung ist erforderlich")
	}
	if tooLong(c.ClaimNumber, 100) {
		return Invalid("Die Schadennummer ist zu lang")
	}
	if !DamageTypes[c.DamageType] {
		return Invalid("Unbekannte Schadensart")
	}
	if !validAmounts(c.DamageAmount, c.ClaimAmount) {
		return Invalid("Beträge müssen zwischen 0 und 100 Mrd. Euro liegen")
	}
	if !validDate(c.IncidentDate) {
		return Invalid("Das Schadensdatum ist ungültig (JJJJ-MM-TT)")
	}
	if c.IncidentDate != nil && *c.IncidentDate > today {
		return Invalid("Das Schadensdatum darf nicht in der Zukunft liegen")
	}
	return nil
}

// Transition describes a requested status change. Amount is the claimed, approved
// or paid amount in cents, depending on the target status.
type Transition struct {
	To     string
	Amount *int64
	Notes  string
}

// Apply moves the claim to the next status and returns the matching history entry.
func (c *InsuranceClaim) Apply(t Transition, now time.Time) (*ClaimEvent, error) {
	if t.To == "" {
		return nil, ErrStatusRequired
	}
	if !ValidClaimStatuses[t.To] {
		return nil, Invalid("Unbekannter Status")
	}
	if !ValidateClaimTransition(c.Status, t.To) {
		return nil, ErrInvalidStatusTransition
	}
	notes := strings.TrimSpace(t.Notes)
	if t.Amount != nil && !ValidAmount(*t.Amount) {
		return nil, Invalid("Beträge müssen zwischen 0 und 100 Mrd. Euro liegen")
	}

	event := &ClaimEvent{ID: uuid.New(), ClaimID: c.ID, TenantID: c.TenantID, FromStatus: c.Status, ToStatus: t.To, Notes: notes}
	switch t.To {
	case StatusClaimSubmitted:
		if t.Amount != nil {
			c.ClaimAmount = *t.Amount
		}
		if c.ClaimAmount == 0 {
			return nil, Invalid("Zum Einreichen ist der geforderte Betrag erforderlich")
		}
		amount := c.ClaimAmount
		event.Amount = &amount
	case StatusClaimApproved:
		if t.Amount == nil || *t.Amount == 0 {
			return nil, Invalid("Zur Bewilligung ist der bewilligte Betrag erforderlich")
		}
		c.ApprovedAmount, event.Amount = t.Amount, t.Amount
	case StatusClosed:
		if t.Amount == nil {
			return nil, Invalid("Zum Abschluss ist der ausgezahlte Betrag erforderlich")
		}
		c.PaidAmount, event.Amount = t.Amount, t.Amount
		c.ResolvedAt = &now
	case StatusRejected:
		if notes == "" {
			return nil, Invalid("Bei einer Ablehnung ist die Begründung erforderlich")
		}
		c.RejectionReason, c.ResolvedAt = notes, &now
	default:
		if t.Amount != nil {
			return nil, Invalid("Für diesen Status wird kein Betrag erfasst")
		}
		c.RejectionReason, c.ResolvedAt = "", nil
	}
	c.Status = t.To
	return event, nil
}
