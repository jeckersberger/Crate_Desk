package application

import (
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"github.com/rs/zerolog"
	"time"
)

type AvailabilityRequest struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	StartDate   string    `json:"start_date"`
	EndDate     string    `json:"end_date"`
	Quantity    int       `json:"quantity"`
}
type BatchAvailabilityRequest struct {
	Items []AvailabilityRequest `json:"items"`
}
type AvailabilityResult struct {
	domain.EquipmentAvailability
	Requested int  `json:"requested"`
	Feasible  bool `json:"feasible"`
}
type AvailabilityService struct {
	equipmentRepo    domain.EquipmentRepository
	availabilityRepo domain.AvailabilityRepository
	logger           zerolog.Logger
}

func NewAvailabilityService(equipment domain.EquipmentRepository, availability domain.AvailabilityRepository, logger zerolog.Logger) *AvailabilityService {
	return &AvailabilityService{equipmentRepo: equipment, availabilityRepo: availability, logger: logger}
}

// AvailabilityBounds reads a window given by dates (the last day is included) or
// by exact times in RFC 3339.
func AvailabilityBounds(start, end string) (time.Time, time.Time, error) {
	from, until, err := rental.ParseBounds(start, end)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if rental.BillingDays(from, until, rental.BillingCalendar) > domain.AvailabilityMaxDays {
		return time.Time{}, time.Time{}, apperrors.Wrap(apperrors.ErrBadRequest, "Der Zeitraum darf höchstens 366 Tage umfassen.")
	}
	return from, until, nil
}
func validateAvailabilityRequest(req AvailabilityRequest) (time.Time, time.Time, error) {
	if req.EquipmentID == uuid.Nil || req.Quantity < 1 || int64(req.Quantity) > 2147483647 {
		return time.Time{}, time.Time{}, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte ein Gerät und eine Menge ab 1 angeben.")
	}
	return AvailabilityBounds(req.StartDate, req.EndDate)
}
func (s *AvailabilityService) CheckSingle(ctx context.Context, tenant uuid.UUID, req AvailabilityRequest) (*AvailabilityResult, error) {
	from, to, err := validateAvailabilityRequest(req)
	if err != nil {
		return nil, err
	}
	detail, err := s.GetEquipmentAvailability(ctx, tenant, req.EquipmentID, from, to)
	if err != nil {
		return nil, err
	}
	return &AvailabilityResult{EquipmentAvailability: *detail, Requested: req.Quantity, Feasible: detail.Available >= int64(req.Quantity)}, nil
}
func (s *AvailabilityService) CheckBatch(ctx context.Context, tenant uuid.UUID, req BatchAvailabilityRequest) ([]AvailabilityResult, error) {
	if len(req.Items) < 1 || len(req.Items) > domain.AvailabilityMaxBatch {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte 1 bis 100 Geräte angeben.")
	}
	seen := map[uuid.UUID]bool{}
	windows := make([]domain.EquipmentWindow, 0, len(req.Items))
	for _, item := range req.Items {
		from, to, err := validateAvailabilityRequest(item)
		if err != nil {
			return nil, err
		}
		if seen[item.EquipmentID] {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Jedes Gerät darf nur einmal angegeben werden.")
		}
		seen[item.EquipmentID] = true
		windows = append(windows, domain.EquipmentWindow{EquipmentID: item.EquipmentID, From: from, To: to})
	}
	details, err := s.availabilityRepo.GetEquipmentAvailabilities(ctx, tenant, windows)
	if err != nil {
		return nil, err
	}
	results := make([]AvailabilityResult, 0, len(details))
	for i, detail := range details {
		results = append(results, AvailabilityResult{EquipmentAvailability: *detail, Requested: req.Items[i].Quantity, Feasible: detail.Available >= int64(req.Items[i].Quantity)})
	}
	return results, nil
}
func (s *AvailabilityService) GetTypeAvailability(ctx context.Context, tenant uuid.UUID, from, to time.Time, category *uuid.UUID) ([]domain.TypeAvailabilitySummary, error) {
	return s.availabilityRepo.GetTypeAvailability(ctx, tenant, domain.AvailabilityFilter{From: from, To: to, CategoryID: category})
}
func (s *AvailabilityService) ListShortages(ctx context.Context, tenant uuid.UUID, from, to time.Time) ([]domain.EquipmentShortage, error) {
	return s.availabilityRepo.ListShortages(ctx, tenant, from, to)
}
func (s *AvailabilityService) GetEquipmentAvailability(ctx context.Context, tenant, id uuid.UUID, from, to time.Time) (*domain.EquipmentAvailability, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if id == uuid.Nil {
		return nil, apperrors.ErrBadRequest
	}
	// Keeps domain repository test doubles and all legacy callers tenant scoped.
	if _, err := s.equipmentRepo.GetByID(ctx, id, tenant); err != nil {
		return nil, err
	}
	return s.availabilityRepo.GetEquipmentAvailability(ctx, tenant, id, from, to)
}
func (s *AvailabilityService) GetEquipmentBookings(ctx context.Context, tenant, id uuid.UUID, from, to time.Time) ([]domain.EquipmentBooking, error) {
	return s.availabilityRepo.GetEquipmentBookings(ctx, tenant, id, from, to)
}
