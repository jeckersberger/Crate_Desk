package application

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

// SubRentalInput holds the editable content of a sub-rental. The status is not
// part of it; it only changes through ChangeStatus.
type SubRentalInput struct {
	PartnerID       uuid.UUID  `json:"partner_id"`
	ItemDescription string     `json:"item_description"`
	Quantity        int        `json:"quantity"`
	EquipmentID     *uuid.UUID `json:"equipment_id"`
	ProjectID       *uuid.UUID `json:"project_id"`
	StartDate       string     `json:"start_date"`
	EndDate         string     `json:"end_date"`
	TotalCost       *int64     `json:"total_cost"`
	Notes           string     `json:"notes"`
}

// UpdateSubRentalInput additionally names the revision the user has edited.
type UpdateSubRentalInput struct {
	SubRentalInput
	ExpectedRevision int `json:"expected_revision"`
}

// ChangeStatusInput moves a sub-rental to its next status.
type ChangeStatusInput struct {
	Status           string `json:"status"`
	Note             string `json:"note"`
	ExpectedRevision int    `json:"expected_revision"`
}

// Caller identifies the authenticated user. Authorization is forwarded to the
// project service so that it applies its own tenant check.
type Caller struct {
	TenantID      uuid.UUID
	Actor         domain.Actor
	Authorization string
}

// RequestService implements the use cases for sub-rentals.
type RequestService struct {
	requestRepo domain.FederationRequestRepository
	partnerRepo domain.FederationPartnerRepository
	projects    domain.ProjectDirectory
	logger      zerolog.Logger
}

// NewRequestService constructs a new RequestService.
func NewRequestService(
	requestRepo domain.FederationRequestRepository,
	partnerRepo domain.FederationPartnerRepository,
	projects domain.ProjectDirectory,
	logger zerolog.Logger,
) *RequestService {
	return &RequestService{
		requestRepo: requestRepo,
		partnerRepo: partnerRepo,
		projects:    projects,
		logger:      logger.With().Str("service", "request").Logger(),
	}
}

// Create records a new sub-rental in status "pending".
func (s *RequestService) Create(ctx context.Context, caller Caller, input SubRentalInput) (*domain.FederationRequest, error) {
	request := &domain.FederationRequest{
		ID: uuid.New(), TenantID: caller.TenantID, Status: domain.RequestStatusPending,
		Revision: 1, RequestedBy: &caller.Actor.ID,
	}
	if err := s.apply(ctx, caller, request, input); err != nil {
		return nil, err
	}
	event := &domain.RequestEvent{ID: uuid.New(), ToStatus: request.Status, ActorID: caller.Actor.ID, ActorName: caller.Actor.Name}
	if err := s.requestRepo.Create(ctx, request, event); err != nil {
		return nil, logUnexpected(s.logger, err, caller.TenantID, "create sub-rental")
	}
	return s.GetByID(ctx, request.ID, caller.TenantID)
}

// GetByID retrieves a sub-rental including its history.
func (s *RequestService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.FederationRequest, error) {
	request, err := s.requestRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, logUnexpected(s.logger, err, tenantID, "get sub-rental")
	}
	return request, nil
}

// List returns a filtered, paginated list of sub-rentals.
func (s *RequestService) List(ctx context.Context, tenantID uuid.UUID, filter domain.RequestFilter) ([]*domain.FederationRequest, int64, error) {
	if filter.Status != nil && !domain.ValidRequestStatus(*filter.Status) {
		return nil, 0, domain.ErrInvalidRequestStatus
	}
	filter.Page, filter.PerPage = pageDefaults(filter.Page, filter.PerPage)
	items, total, err := s.requestRepo.List(ctx, tenantID, filter)
	if err != nil {
		return nil, 0, logUnexpected(s.logger, err, tenantID, "list sub-rentals")
	}
	return items, total, nil
}

// Update changes the content of an open sub-rental.
func (s *RequestService) Update(ctx context.Context, caller Caller, id uuid.UUID, input UpdateSubRentalInput) (*domain.FederationRequest, error) {
	request, err := s.load(ctx, caller, id, input.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	if request.IsClosed() {
		return nil, domain.ErrRequestClosed
	}
	if err := s.apply(ctx, caller, request, input.SubRentalInput); err != nil {
		return nil, err
	}
	if err := s.requestRepo.Update(ctx, request, nil); err != nil {
		return nil, logUnexpected(s.logger, err, caller.TenantID, "update sub-rental")
	}
	return s.GetByID(ctx, id, caller.TenantID)
}

// ChangeStatus moves a sub-rental along its state machine and records who did it.
func (s *RequestService) ChangeStatus(ctx context.Context, caller Caller, id uuid.UUID, input ChangeStatusInput) (*domain.FederationRequest, error) {
	request, err := s.load(ctx, caller, id, input.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	event, err := request.Transition(input.Status, input.Note, caller.Actor)
	if err != nil {
		return nil, err
	}
	if err := s.requestRepo.Update(ctx, request, event); err != nil {
		return nil, logUnexpected(s.logger, err, caller.TenantID, "change sub-rental status")
	}
	return s.GetByID(ctx, id, caller.TenantID)
}

func (s *RequestService) load(ctx context.Context, caller Caller, id uuid.UUID, expectedRevision int) (*domain.FederationRequest, error) {
	request, err := s.GetByID(ctx, id, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if request.Revision != expectedRevision {
		return nil, domain.ErrRevisionConflict
	}
	return request, nil
}

// apply validates the input and resolves partner and project. An unchanged
// partner may meanwhile be inactive; only a newly chosen one must be active.
func (s *RequestService) apply(ctx context.Context, caller Caller, request *domain.FederationRequest, input SubRentalInput) error {
	request.ItemDescription = input.ItemDescription
	request.Quantity = input.Quantity
	request.EquipmentID = input.EquipmentID
	request.StartDate, request.EndDate = input.StartDate, input.EndDate
	request.TotalCost = input.TotalCost
	request.Notes = strings.TrimSpace(input.Notes)
	if err := request.Validate(); err != nil {
		return err
	}
	if request.PartnerID == nil || *request.PartnerID != input.PartnerID {
		partner, err := s.partnerRepo.GetByID(ctx, input.PartnerID, caller.TenantID)
		if err != nil {
			return logUnexpected(s.logger, err, caller.TenantID, "get partner for sub-rental")
		}
		if partner.Status != domain.PartnerStatusActive {
			return domain.ErrPartnerNotActive
		}
		request.PartnerID, request.PartnerName = &partner.ID, partner.PartnerName
	}
	if input.ProjectID == nil {
		request.ProjectID, request.ProjectName = nil, ""
		return nil
	}
	if request.ProjectID != nil && *request.ProjectID == *input.ProjectID {
		return nil
	}
	name, err := s.projects.ProjectName(ctx, caller.Authorization, caller.TenantID, *input.ProjectID)
	if err != nil {
		return logUnexpected(s.logger, err, caller.TenantID, "resolve project for sub-rental")
	}
	request.ProjectID, request.ProjectName = input.ProjectID, name
	return nil
}
