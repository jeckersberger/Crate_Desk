package domain

import (
	"time"

	"github.com/google/uuid"
)

// Project status constants
const (
	ProjectStatusInquiry       = "inquiry"
	ProjectStatusOfferSent     = "offer_sent"
	ProjectStatusConfirmed     = "confirmed"
	ProjectStatusInPreparation = "in_preparation"
	ProjectStatusActive        = "active"
	ProjectStatusCompleted     = "completed"
	ProjectStatusInvoiced      = "invoiced"
	ProjectStatusArchived      = "archived"
	ProjectStatusCancelled     = "cancelled"

	// Kept for backward compatibility; maps to "inquiry".
	ProjectStatusDraft = ProjectStatusInquiry
)

var validProjectStatuses = map[string]bool{
	ProjectStatusInquiry:       true,
	ProjectStatusOfferSent:     true,
	ProjectStatusConfirmed:     true,
	ProjectStatusInPreparation: true,
	ProjectStatusActive:        true,
	ProjectStatusCompleted:     true,
	ProjectStatusInvoiced:      true,
	ProjectStatusArchived:      true,
	ProjectStatusCancelled:     true,
}

// Project Equipment status constants
const (
	PEStatusPlanned    = "planned"
	PEStatusConfirmed  = "confirmed"
	PEStatusCheckedOut = "checked_out"
	PEStatusReturned   = "returned"
)

var validPEStatuses = map[string]bool{
	PEStatusPlanned:    true,
	PEStatusConfirmed:  true,
	PEStatusCheckedOut: true,
	PEStatusReturned:   true,
}

// Packlist status constants
const (
	PacklistStatusDraft    = "draft"
	PacklistStatusPacking  = "packing"
	PacklistStatusComplete = "complete"
)

// PacklistItem status constants
const (
	PacklistItemStatusPlanned  = "planned"
	PacklistItemStatusPacked   = "packed"
	PacklistItemStatusLoaded   = "loaded"
	PacklistItemStatusOnSite   = "on_site"
	PacklistItemStatusReturned = "returned"
	PacklistItemStatusDamaged  = "damaged"
)

var validPacklistItemStatuses = map[string]bool{
	PacklistItemStatusPlanned:  true,
	PacklistItemStatusPacked:   true,
	PacklistItemStatusLoaded:   true,
	PacklistItemStatusOnSite:   true,
	PacklistItemStatusReturned: true,
	PacklistItemStatusDamaged:  true,
}

// validItemTransitions defines allowed status transitions for packlist items.
// "damaged" is handled separately (any status can transition to damaged).
var validItemTransitions = map[string][]string{
	PacklistItemStatusPlanned: {PacklistItemStatusPacked},
	PacklistItemStatusPacked:  {PacklistItemStatusLoaded},
	PacklistItemStatusLoaded:  {PacklistItemStatusOnSite},
	PacklistItemStatusOnSite:  {PacklistItemStatusReturned},
}

// ValidateItemStatus checks whether the given status is a valid packlist item status.
func ValidateItemStatus(s string) bool {
	return validPacklistItemStatuses[s]
}

// ValidateItemTransition checks whether transitioning from currentStatus to
// newStatus is allowed by the packlist item state machine.
func ValidateItemTransition(currentStatus, newStatus string) bool {
	if !validPacklistItemStatuses[newStatus] {
		return false
	}
	// Any status can transition to damaged (parallel status).
	if newStatus == PacklistItemStatusDamaged {
		return true
	}
	allowed, ok := validItemTransitions[currentStatus]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == newStatus {
			return true
		}
	}
	return false
}

// Reservation status constants
const (
	ReservationStatusPending   = "pending"
	ReservationStatusConfirmed = "confirmed"
	ReservationStatusCancelled = "cancelled"
)

// Project represents a rental project with all its metadata.
type Project struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"tenant_id"`
	Name          string     `json:"name"`
	ProjectNumber string     `json:"project_number"`
	Description   string     `json:"description"`
	Status        string     `json:"status"`
	CustomerID    *uuid.UUID `json:"customer_id,omitempty"`
	ContactName   string     `json:"contact_name"`
	ContactEmail  string     `json:"contact_email"`
	ContactPhone  string     `json:"contact_phone"`
	VenueName     string     `json:"venue_name"`
	VenueAddress  string     `json:"venue_address"`
	VenueLat      *float64   `json:"venue_lat,omitempty"`
	VenueLng      *float64   `json:"venue_lng,omitempty"`
	StartDate     *time.Time `json:"start_date,omitempty"`
	EndDate       *time.Time `json:"end_date,omitempty"`
	SetupDate     *time.Time `json:"setup_date,omitempty"`
	TeardownDate  *time.Time `json:"teardown_date,omitempty"`
	// Exact times are optional. Without one the date above counts as a whole day.
	StartAt    *time.Time `json:"start_at,omitempty"`
	EndAt      *time.Time `json:"end_at,omitempty"`
	SetupAt    *time.Time `json:"setup_at,omitempty"`
	TeardownAt *time.Time `json:"teardown_at,omitempty"`
	// Derived: material is needed from here until there, the end is excluded.
	OccupiedFrom  *time.Time `json:"occupied_from,omitempty"`
	OccupiedUntil *time.Time `json:"occupied_until,omitempty"`
	Color         string     `json:"color"`
	Budget        int64      `json:"budget"`
	Currency      string     `json:"currency"`
	ManagerID     *uuid.UUID `json:"manager_id,omitempty"`
	Notes         string     `json:"notes"`
	QuoteID       *uuid.UUID `json:"quote_id,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// ValidateStatus checks whether the given status string is a valid project status.
func (p *Project) ValidateStatus(s string) bool {
	return validProjectStatuses[s]
}

// validTransitions defines allowed status transitions.
// "any -> cancelled" is handled separately (all except archived).
var validTransitions = map[string][]string{
	ProjectStatusInquiry:       {ProjectStatusOfferSent},
	ProjectStatusOfferSent:     {ProjectStatusConfirmed, ProjectStatusCancelled},
	ProjectStatusConfirmed:     {ProjectStatusInPreparation, ProjectStatusCancelled},
	ProjectStatusInPreparation: {ProjectStatusActive, ProjectStatusCancelled},
	ProjectStatusActive:        {ProjectStatusCompleted},
	ProjectStatusCompleted:     {ProjectStatusInvoiced, ProjectStatusActive},
	ProjectStatusInvoiced:      {ProjectStatusArchived},
}

// ValidateTransition checks whether transitioning from the current status to
// newStatus is allowed by the state machine.
func (p *Project) ValidateTransition(newStatus string) bool {
	if !validProjectStatuses[newStatus] {
		return false
	}
	// Any status except archived can transition to cancelled.
	if newStatus == ProjectStatusCancelled {
		return p.Status != ProjectStatusArchived
	}
	allowed, ok := validTransitions[p.Status]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == newStatus {
			return true
		}
	}
	return false
}

// ValidateStatusChange is shared by form updates and explicit status commands.
// An unchanged status is a valid retry. Reopening completed work still requires
// the authoritative rental gate in the public lifecycle workflow.
func (p *Project) ValidateStatusChange(newStatus string) error {
	if !p.ValidateStatus(newStatus) {
		return ErrInvalidProjectStatus
	}
	if p.Status != newStatus && !p.ValidateTransition(newStatus) {
		return ErrInvalidStatusTransition
	}
	return nil
}

// StatusColor returns a hex color for calendar rendering based on project status.
func StatusColor(status string) string {
	switch status {
	case ProjectStatusInquiry:
		return "#64748b"
	case ProjectStatusOfferSent:
		return "#f59e0b"
	case ProjectStatusConfirmed:
		return "#3b82f6"
	case ProjectStatusInPreparation:
		return "#6366f1"
	case ProjectStatusActive:
		return "#22c55e"
	case ProjectStatusCompleted:
		return "#8b5cf6"
	case ProjectStatusInvoiced:
		return "#14b8a6"
	case ProjectStatusCancelled:
		return "#ef4444"
	case ProjectStatusArchived:
		return "#94a3b8"
	default:
		return "#3b82f6"
	}
}

// ProjectEquipment represents an equipment assignment to a project.
type ProjectEquipment struct {
	RequirementID   *uuid.UUID `json:"requirement_id,omitempty"`
	SourceKind      string     `json:"source_kind"`
	CheckedOut      int        `json:"checked_out"`
	Returned        int        `json:"returned"`
	ReturnedDamaged int        `json:"returned_damaged"`
	Outstanding     int        `json:"outstanding"`
	Consumed        int        `json:"consumed"` // used-up consumables, included in Returned
	ID              uuid.UUID  `json:"id"`
	ProjectID       uuid.UUID  `json:"project_id"`
	EquipmentID     uuid.UUID  `json:"equipment_id"`
	Quantity        int        `json:"quantity"`
	AllocatedFrom   *time.Time `json:"allocated_from,omitempty"`
	AllocatedUntil  *time.Time `json:"allocated_until,omitempty"`
	Status          string     `json:"status"`
	Notes           string     `json:"notes"`
	CreatedAt       time.Time  `json:"created_at"`
}

// Packlist represents a packing list for a project.
type Packlist struct {
	ReconciliationRequired bool       `json:"reconciliation_required"`
	OperationID            *uuid.UUID `json:"operation_id,omitempty"`
	Revision               int64      `json:"revision"`
	ID                     uuid.UUID  `json:"id"`
	ProjectID              uuid.UUID  `json:"project_id"`
	TenantID               uuid.UUID  `json:"tenant_id"`
	Name                   string     `json:"name"`
	Status                 string     `json:"status"`
	CreatedBy              *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
}

// PacklistItem represents a single item within a packlist.
type PacklistItem struct {
	OperationID            *uuid.UUID `json:"operation_id,omitempty"`
	AllocationID           *uuid.UUID `json:"allocation_id,omitempty"`
	PackingRevision        int64      `json:"packing_revision"`
	ReconciliationRequired bool       `json:"reconciliation_required"`
	QuantityCheckedOut     int        `json:"quantity_checked_out"`
	QuantityDamaged        int        `json:"quantity_damaged"`
	QuantityConsumed       int        `json:"quantity_consumed"` // used-up consumables, included in QuantityReturned
	Outstanding            int        `json:"outstanding"`
	SourceKind             string     `json:"source_kind"`
	ID                     uuid.UUID  `json:"id"`
	PacklistID             uuid.UUID  `json:"packlist_id"`
	EquipmentID            uuid.UUID  `json:"equipment_id"`
	QuantityPlanned        int        `json:"quantity_planned"`
	QuantityPacked         int        `json:"quantity_packed"`
	QuantityReturned       int        `json:"quantity_returned"`
	Status                 string     `json:"status"`
	Damaged                bool       `json:"damaged"`
	PackedBy               *uuid.UUID `json:"packed_by,omitempty"`
	PackedAt               *time.Time `json:"packed_at,omitempty"`
	Notes                  string     `json:"notes"`
}

// PacklistSummary holds aggregated status counts for a packlist.
type PacklistSummary struct {
	Total    int `json:"total"`
	Planned  int `json:"planned"`
	Packed   int `json:"packed"`
	Loaded   int `json:"loaded"`
	OnSite   int `json:"on_site"`
	Returned int `json:"returned"`
	Damaged  int `json:"damaged"`
}

// Reservation represents an equipment reservation for a project.
type Reservation struct {
	OperationID            *uuid.UUID `json:"operation_id,omitempty"`
	RentalRequirementID    *uuid.UUID `json:"rental_requirement_id,omitempty"`
	RentalRevision         int64      `json:"rental_revision"`
	AllocationID           *uuid.UUID `json:"allocation_id,omitempty"`
	ReconciliationRequired bool       `json:"reconciliation_required"`
	ID                     uuid.UUID  `json:"id"`
	TenantID               uuid.UUID  `json:"tenant_id"`
	ProjectID              uuid.UUID  `json:"project_id"`
	EquipmentID            uuid.UUID  `json:"equipment_id"`
	Quantity               int        `json:"quantity"`
	StartDate              time.Time  `json:"start_date"`
	EndDate                time.Time  `json:"end_date"`
	StartsAt               time.Time  `json:"starts_at"`
	EndsAt                 time.Time  `json:"ends_at"` // excluded
	Status                 string     `json:"status"`
	CreatedAt              time.Time  `json:"created_at"`
}

// ProjectFilter holds filter/pagination parameters for listing projects.
type ProjectFilter struct {
	Page       int        `json:"page"`
	PerPage    int        `json:"per_page"`
	Status     *string    `json:"status,omitempty"`
	Search     *string    `json:"search,omitempty"`
	CustomerID *uuid.UUID `json:"customer_id,omitempty"`
	StartAfter *time.Time `json:"start_after,omitempty"`
	EndBefore  *time.Time `json:"end_before,omitempty"`
	// View narrows and sorts the list by what is to be done; empty keeps the old order.
	View ProjectView `json:"view,omitempty"`
	// IDs selects exactly these projects.
	IDs []uuid.UUID `json:"ids,omitempty"`
}
