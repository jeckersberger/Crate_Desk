package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// VehicleInput holds the data needed to create or replace a vehicle. The status
// is not part of it; it changes only through ChangeStatus.
type VehicleInput struct {
	Name                string   `json:"name"`
	LicensePlate        string   `json:"license_plate,omitempty"`
	Type                string   `json:"type,omitempty"`
	CapacityKg          *int     `json:"capacity_kg,omitempty"`
	CapacityDescription string   `json:"capacity_description,omitempty"`
	PayloadKg           *int     `json:"payload_kg,omitempty"`
	VolumeM3            *float64 `json:"volume_m3,omitempty"`
	LoadingLengthCm     *int     `json:"loading_length_cm,omitempty"`
	LoadingWidthCm      *int     `json:"loading_width_cm,omitempty"`
	LoadingHeightCm     *int     `json:"loading_height_cm,omitempty"`
	LicenseClass        string   `json:"license_class,omitempty"`
	FuelType            string   `json:"fuel_type,omitempty"`
	FuelConsumption     *int     `json:"fuel_consumption,omitempty"`
	OdometerKm          *int     `json:"odometer_km,omitempty"`
	HUDueDate           *string  `json:"hu_due_date,omitempty"`
	UVVDueDate          *string  `json:"uvv_due_date,omitempty"`
	KmRateCents         *int     `json:"km_rate_cents,omitempty"`
	Notes               string   `json:"notes,omitempty"`
}

// apply copies the input to the vehicle. Omitted payload, volume and fuel data
// keep their value; all other omitted fields are cleared.
func (in VehicleInput) apply(v *domain.Vehicle) error {
	v.Name = strings.TrimSpace(in.Name)
	v.LicensePlate = strings.TrimSpace(in.LicensePlate)
	if in.Type != "" {
		v.Type = in.Type
	}
	if in.CapacityKg != nil {
		v.CapacityKg = in.CapacityKg
	}
	if in.CapacityDescription != "" {
		v.CapacityDescription = in.CapacityDescription
	}
	if in.PayloadKg != nil {
		v.PayloadKg = *in.PayloadKg
	}
	if in.VolumeM3 != nil {
		v.VolumeM3 = *in.VolumeM3
	}
	if in.FuelType != "" {
		v.FuelType = in.FuelType
	}
	if in.FuelConsumption != nil {
		v.FuelConsumption = *in.FuelConsumption
	}
	v.LoadingLengthCm, v.LoadingWidthCm, v.LoadingHeightCm = in.LoadingLengthCm, in.LoadingWidthCm, in.LoadingHeightCm
	v.LicenseClass = in.LicenseClass
	v.OdometerKm = in.OdometerKm
	v.HUDueDate, v.UVVDueDate = in.HUDueDate, in.UVVDueDate
	v.KmRateCents = in.KmRateCents
	v.Notes = strings.TrimSpace(in.Notes)
	return v.Validate()
}

// VehicleService implements the application-level use cases for vehicles.
type VehicleService struct {
	vehicles domain.VehicleRepository
	orders   domain.TransportOrderRepository
	tx       domain.TxManager
	logger   zerolog.Logger
}

// NewVehicleService constructs a new VehicleService.
func NewVehicleService(
	vehicles domain.VehicleRepository,
	orders domain.TransportOrderRepository,
	tx domain.TxManager,
	logger zerolog.Logger,
) *VehicleService {
	return &VehicleService{
		vehicles: vehicles, orders: orders, tx: tx,
		logger: logger.With().Str("service", "vehicle").Logger(),
	}
}

// Create creates a new vehicle for a tenant.
func (s *VehicleService) Create(ctx context.Context, tenantID uuid.UUID, in VehicleInput) (*domain.Vehicle, error) {
	vehicle := &domain.Vehicle{
		ID: uuid.New(), TenantID: tenantID, Type: domain.VehicleTypeVan, FuelType: "diesel", IsActive: true,
	}
	if err := in.apply(vehicle); err != nil {
		return nil, err
	}
	if err := s.vehicles.Create(ctx, vehicle); err != nil {
		return nil, fmt.Errorf("create vehicle: %w", err)
	}
	s.logger.Info().Str("vehicle_id", vehicle.ID.String()).Str("tenant_id", tenantID.String()).Msg("vehicle created")
	return s.GetByID(ctx, vehicle.ID, tenantID)
}

// List returns all vehicles for a tenant.
func (s *VehicleService) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Vehicle, error) {
	vehicles, err := s.vehicles.List(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list vehicles: %w", err)
	}
	for _, vehicle := range vehicles {
		vehicle.DeriveStatus()
	}
	return vehicles, nil
}

// GetByID returns a vehicle by its ID within a tenant scope.
func (s *VehicleService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Vehicle, error) {
	vehicle, err := s.vehicles.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get vehicle: %w", err)
	}
	vehicle.DeriveStatus()
	return vehicle, nil
}

// Update replaces the master data of an existing vehicle.
func (s *VehicleService) Update(ctx context.Context, id, tenantID uuid.UUID, in VehicleInput) (*domain.Vehicle, error) {
	return s.change(ctx, id, tenantID, in.apply)
}

// ChangeStatus sends a vehicle to the workshop, retires or reactivates it.
func (s *VehicleService) ChangeStatus(ctx context.Context, id, tenantID uuid.UUID, target string) (*domain.Vehicle, error) {
	return s.change(ctx, id, tenantID, func(vehicle *domain.Vehicle) error {
		open, err := s.orders.CountByVehicle(ctx, tenantID, id, uuid.Nil, domain.OpenStatuses)
		if err != nil {
			return err
		}
		return vehicle.ChangeStatus(target, open)
	})
}

// change loads the locked vehicle, applies fn and stores the result atomically.
// The lock is the same one bookings take, so a tour cannot slip in between.
func (s *VehicleService) change(ctx context.Context, id, tenantID uuid.UUID, fn func(*domain.Vehicle) error) (*domain.Vehicle, error) {
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.vehicles.Lock(ctx, id, tenantID); err != nil {
			return err
		}
		vehicle, err := s.vehicles.GetByID(ctx, id, tenantID)
		if err != nil {
			return err
		}
		if err := fn(vehicle); err != nil {
			return err
		}
		return s.vehicles.Update(ctx, vehicle)
	})
	if err != nil {
		return nil, fmt.Errorf("update vehicle: %w", err)
	}
	s.logger.Info().Str("vehicle_id", id.String()).Str("tenant_id", tenantID.String()).Msg("vehicle updated")
	return s.GetByID(ctx, id, tenantID)
}

// Delete removes a vehicle that was never used on a tour.
func (s *VehicleService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if err := s.vehicles.Delete(ctx, id, tenantID); err != nil {
		return fmt.Errorf("delete vehicle: %w", err)
	}
	s.logger.Info().Str("vehicle_id", id.String()).Str("tenant_id", tenantID.String()).Msg("vehicle deleted")
	return nil
}
