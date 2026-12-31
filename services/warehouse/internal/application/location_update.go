package application

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// Update renames, moves or activates/deactivates a tenant-scoped stock location.
func (s *LocationService) Update(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
	req UpdateLocationRequest,
) (*domain.StockLocation, error) {
	if req.Code == nil && req.Barcode == nil && req.Placement == nil && req.IsActive == nil {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Es wurde keine Änderung angegeben. Bitte die Eingaben prüfen.")
	}
	existing, err := s.locationRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("update stock location – fetch: %w", err)
	}
	next := *existing
	candidate := CreateLocationRequest{Code: existing.Code, Barcode: existing.Barcode, RackID: existing.RackID, ZoneID: existing.ZoneID, WarehouseID: existing.WarehouseID}
	assign(&candidate.Code, req.Code)
	assign(&candidate.Barcode, req.Barcode)
	if req.Placement != nil {
		candidate.RackID, candidate.ZoneID, candidate.WarehouseID = req.Placement.RackID, req.Placement.ZoneID, req.Placement.WarehouseID
	}
	if err := s.validateLocation(ctx, tenantID, &candidate); err != nil {
		return nil, err
	}
	next.Code, next.Barcode = candidate.Code, candidate.Barcode
	next.RackID, next.ZoneID, next.WarehouseID = candidate.RackID, candidate.ZoneID, candidate.WarehouseID

	// Moving the place to another building would move its stock without a booking.
	if existing.WarehouseID != nil && (next.WarehouseID == nil || *next.WarehouseID != *existing.WarehouseID) {
		if err := requireEmpty(ctx, s.stock, req.Authorization, []uuid.UUID{id}, "Auf diesem Platz", "einem anderen Lager zuordnen"); err != nil {
			return nil, err
		}
	}
	if req.IsActive != nil {
		if !*req.IsActive && existing.Enabled {
			if err := requireEmpty(ctx, s.stock, req.Authorization, []uuid.UUID{id}, "Auf diesem Platz", "deaktivieren"); err != nil {
				return nil, err
			}
		}
		next.Enabled = *req.IsActive
	}
	next.IsActive = next.Enabled
	if next.WarehouseID != nil {
		warehouse, err := s.warehouseRepo.GetByID(ctx, *next.WarehouseID, tenantID)
		if err != nil {
			return nil, err
		}
		if req.IsActive != nil && *req.IsActive && !warehouse.IsActive {
			return nil, apperrors.New("WAREHOUSE_INACTIVE", "Das Lager dieses Platzes ist deaktiviert. Bitte zuerst das Lager wieder aktivieren.", 409)
		}
		next.IsActive = next.Enabled && warehouse.IsActive
	}
	if err := s.locationRepo.Update(ctx, &next); err != nil {
		s.logger.Error().Err(err).Str("location_id", id.String()).Str("tenant_id", tenantID.String()).Msg("failed to update stock location")
		return nil, fmt.Errorf("update stock location: %w", err)
	}
	s.logger.Info().Str("location_id", id.String()).Str("tenant_id", tenantID.String()).Msg("stock location updated")
	return &next, nil
}

// Directory lists every place with its rack, zone and warehouse.
func (s *LocationService) Directory(ctx context.Context, tenantID uuid.UUID) ([]*domain.DirectoryPlace, error) {
	places, err := s.locationRepo.Directory(ctx, tenantID)
	if err != nil {
		s.logger.Error().Err(err).Str("tenant_id", tenantID.String()).Msg("failed to list places")
		return nil, err
	}
	if places == nil {
		places = []*domain.DirectoryPlace{}
	}
	return places, nil
}
