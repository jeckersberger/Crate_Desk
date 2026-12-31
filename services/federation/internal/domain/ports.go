package domain

import (
	"context"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Filters
// ---------------------------------------------------------------------------

// PartnerFilter holds optional criteria for listing federation partners.
type PartnerFilter struct {
	Status  *string `json:"status,omitempty"`
	Page    int     `json:"page"`
	PerPage int     `json:"per_page"`
}

// RequestFilter holds optional criteria for listing federation requests.
type RequestFilter struct {
	PartnerID *uuid.UUID `json:"partner_id,omitempty"`
	ProjectID *uuid.UUID `json:"project_id,omitempty"`
	Status    *string    `json:"status,omitempty"`
	Page      int        `json:"page"`
	PerPage   int        `json:"per_page"`
}

// ---------------------------------------------------------------------------
// Repository ports (driven / secondary adapters)
// ---------------------------------------------------------------------------

// FederationPartnerRepository defines persistence operations for FederationPartner aggregates.
type FederationPartnerRepository interface {
	Create(ctx context.Context, partner *FederationPartner) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*FederationPartner, error)
	List(ctx context.Context, tenantID uuid.UUID, filter PartnerFilter) ([]*FederationPartner, int64, error)
	Update(ctx context.Context, partner *FederationPartner) error
}

// FederationRequestRepository persists sub-rentals together with their history.
type FederationRequestRepository interface {
	// Create stores the sub-rental and its first history entry atomically.
	Create(ctx context.Context, req *FederationRequest, event *RequestEvent) error
	// GetByID returns the sub-rental including its history.
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*FederationRequest, error)
	List(ctx context.Context, tenantID uuid.UUID, filter RequestFilter) ([]*FederationRequest, int64, error)
	// Update stores the sub-rental if it still has the revision it was read with
	// (else ErrRevisionConflict) and appends event, which may be nil.
	Update(ctx context.Context, req *FederationRequest, event *RequestEvent) error
}

// ProjectDirectory resolves projects of the caller's tenant in the project service.
type ProjectDirectory interface {
	// ProjectName returns ErrProjectNotFound for unknown and foreign projects.
	ProjectName(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error)
}
