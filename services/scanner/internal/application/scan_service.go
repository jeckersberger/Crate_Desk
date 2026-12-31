package application

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
	"time"
)

// ScanService implements the application-level use cases for scanning.
type ScanService struct {
	caseGateway      CaseDispatchGateway
	rentalGateway    RentalGateway
	eventRepo        domain.ScanEventRepository
	deviceRepo       domain.ScannerDeviceRepository
	inventoryBaseURL string // Base URL for inventory service (e.g., "http://inventory:8004")
	logger           zerolog.Logger
}

// NewScanService constructs a new ScanService.
func NewScanService(
	eventRepo domain.ScanEventRepository,
	deviceRepo domain.ScannerDeviceRepository,
	inventoryBaseURL string,
	logger zerolog.Logger,
	gateways ...RentalGateway,
) *ScanService {
	var gateway RentalGateway = rental.NewClient(inventoryBaseURL)
	if len(gateways) > 0 {
		gateway = gateways[0]
	}
	return &ScanService{
		caseGateway:      rental.NewClient(inventoryBaseURL),
		rentalGateway:    gateway,
		eventRepo:        eventRepo,
		deviceRepo:       deviceRepo,
		inventoryBaseURL: inventoryBaseURL,
		logger:           logger.With().Str("service", "scan").Logger(),
	}
}

// Scan records a simple scan event (barcode or RFID lookup).
func (s *ScanService) Scan(
	ctx context.Context,
	tenantID uuid.UUID,
	userID uuid.UUID,
	req ScanRequest,
) (*domain.ScanEvent, error) {
	if req.Barcode == "" && req.RFIDTag == "" {
		return nil, domain.ErrMissingIdentifier
	}

	now := time.Now()
	event := &domain.ScanEvent{
		ID:        uuid.New(),
		TenantID:  tenantID,
		UserID:    userID,
		DeviceID:  req.DeviceID,
		Barcode:   req.Barcode,
		RFIDTag:   req.RFIDTag,
		Action:    domain.ActionScan,
		Timestamp: now,
		SyncedAt:  now,
	}

	if err := s.eventRepo.Create(ctx, event); err != nil {
		s.logger.Error().Err(err).Str("tenant_id", tenantID.String()).Msg("failed to create scan event")
		return nil, fmt.Errorf("scan: %w", err)
	}

	// Update device last_seen (best-effort).
	if req.DeviceID != "" {
		_ = s.deviceRepo.UpdateLastSeen(ctx, tenantID, req.DeviceID)
	}

	s.logger.Info().
		Str("event_id", event.ID.String()).
		Str("tenant_id", tenantID.String()).
		Str("action", domain.ActionScan).
		Msg("scan event recorded")

	return event, nil
}

// ListEvents returns a filtered, paginated list of scan events for a tenant.
func (s *ScanService) ListEvents(
	ctx context.Context,
	tenantID uuid.UUID,
	filter domain.ScanEventFilter,
) ([]*domain.ScanEvent, int64, error) {
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PerPage < 1 {
		filter.PerPage = 20
	}

	items, total, err := s.eventRepo.List(ctx, tenantID, filter)
	if err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to list scan events")
		return nil, 0, fmt.Errorf("list scan events: %w", err)
	}
	return items, total, nil
}
