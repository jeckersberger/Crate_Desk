package application

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

// CreateTransferItemRequest holds the data for a single item in a transfer.
type CreateTransferItemRequest struct {
	EquipmentID string `json:"equipment_id"`
	Quantity    int    `json:"quantity"`
	Notes       string `json:"notes,omitempty"`
}

// CreateTransferRequest holds the data needed to create a new warehouse transfer.
type CreateTransferRequest struct {
	SourceWarehouseID string                      `json:"source_warehouse_id"`
	TargetWarehouseID string                      `json:"target_warehouse_id"`
	Notes             string                      `json:"notes,omitempty"`
	Items             []CreateTransferItemRequest `json:"items"`
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// TransferService implements the application-level use cases for warehouse transfers.
type TransferService struct {
	transferRepo  domain.TransferRepository
	warehouseRepo domain.WarehouseRepository
	logger        zerolog.Logger
}

// NewTransferService constructs a new TransferService.
func NewTransferService(
	transferRepo domain.TransferRepository,
	warehouseRepo domain.WarehouseRepository,
	logger zerolog.Logger,
) *TransferService {
	return &TransferService{
		transferRepo:  transferRepo,
		warehouseRepo: warehouseRepo,
		logger:        logger.With().Str("service", "transfer").Logger(),
	}
}

// Create validates the request and persists a new warehouse transfer with items.
func (s *TransferService) Create(
	ctx context.Context,
	tenantID uuid.UUID,
	userID uuid.UUID,
	req CreateTransferRequest,
) (*domain.WarehouseTransferWithItems, error) {
	// Parse warehouse IDs.
	fromID, err := uuid.Parse(req.SourceWarehouseID)
	if err != nil {
		return nil, fmt.Errorf("invalid source_warehouse_id: %w", err)
	}
	toID, err := uuid.Parse(req.TargetWarehouseID)
	if err != nil {
		return nil, fmt.Errorf("invalid target_warehouse_id: %w", err)
	}

	if fromID == toID {
		return nil, domain.ErrSameWarehouse
	}

	// Validate items.
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("at least one item is required")
	}

	// Verify both warehouses exist within the tenant.
	if _, err := s.warehouseRepo.GetByID(ctx, fromID, tenantID); err != nil {
		return nil, fmt.Errorf("source warehouse lookup: %w", err)
	}
	if _, err := s.warehouseRepo.GetByID(ctx, toID, tenantID); err != nil {
		return nil, fmt.Errorf("target warehouse lookup: %w", err)
	}

	// Build domain objects.
	transfer := &domain.WarehouseTransfer{
		ID:              uuid.New(),
		TenantID:        tenantID,
		FromWarehouseID: fromID,
		ToWarehouseID:   toID,
		Status:          domain.TransferStatusPlanned,
		Notes:           req.Notes,
		CreatedBy:       &userID,
	}

	var items []*domain.WarehouseTransferItem
	for _, ri := range req.Items {
		eqID, parseErr := uuid.Parse(ri.EquipmentID)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid equipment_id %q: %w", ri.EquipmentID, parseErr)
		}
		qty := ri.Quantity
		if qty < 1 {
			qty = 1
		}
		items = append(items, &domain.WarehouseTransferItem{
			ID:          uuid.New(),
			EquipmentID: eqID,
			Quantity:    qty,
			Notes:       ri.Notes,
		})
	}

	if err := s.transferRepo.Create(ctx, transfer, items); err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to create transfer")
		return nil, fmt.Errorf("create transfer: %w", err)
	}

	s.logger.Info().
		Str("transfer_id", transfer.ID.String()).
		Str("tenant_id", tenantID.String()).
		Str("from", fromID.String()).
		Str("to", toID.String()).
		Int("item_count", len(items)).
		Msg("warehouse transfer created")

	return &domain.WarehouseTransferWithItems{
		WarehouseTransfer: transfer,
		Items:             items,
	}, nil
}

// List returns all transfers for a tenant.
func (s *TransferService) List(
	ctx context.Context,
	tenantID uuid.UUID,
) ([]*domain.WarehouseTransfer, error) {
	transfers, err := s.transferRepo.List(ctx, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to list transfers")
		return nil, fmt.Errorf("list transfers: %w", err)
	}
	return transfers, nil
}

// GetByID retrieves a single transfer with its items.
func (s *TransferService) GetByID(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) (*domain.WarehouseTransferWithItems, error) {
	result, err := s.transferRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("transfer_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to get transfer by id")
		return nil, fmt.Errorf("get transfer by id: %w", err)
	}
	return result, nil
}

// Complete marks a transfer as completed.
func (s *TransferService) Complete(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) (*domain.WarehouseTransfer, error) {
	return nil, physicalWorkflowRequired()
}
