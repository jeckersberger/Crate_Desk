package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// vehicleColumns selects a vehicle including the values derived from its tours.
const vehicleColumns = `
	v.id, v.tenant_id, v.name, COALESCE(v.license_plate, ''), COALESCE(v.type, ''), v.capacity_kg,
	COALESCE(v.capacity_description, ''), COALESCE(v.payload_kg, 0), COALESCE(v.volume_m3, 0),
	v.loading_length_cm, v.loading_width_cm, v.loading_height_cm, COALESCE(v.license_class, ''),
	COALESCE(v.fuel_type, ''), COALESCE(v.fuel_consumption, 0), v.odometer_km,
	GREATEST(v.odometer_km, (SELECT MAX(GREATEST(o.km_start, o.km_end)) FROM transport_orders o
		WHERE o.vehicle_id = v.id AND o.tenant_id = v.tenant_id)),
	v.hu_due_date::text, v.uvv_due_date::text, v.km_rate_cents, COALESCE(v.is_active, TRUE), v.in_maintenance,
	EXISTS (SELECT 1 FROM transport_orders o
		WHERE o.vehicle_id = v.id AND o.tenant_id = v.tenant_id AND o.status IN ('loading', 'in_transit', 'delivered')),
	COALESCE(v.notes, ''), v.created_at, v.updated_at`

// VehicleRepo implements domain.VehicleRepository using PostgreSQL.
type VehicleRepo struct {
	pool *pgxpool.Pool
}

// NewVehicleRepo creates a new VehicleRepo.
func NewVehicleRepo(pool *pgxpool.Pool) *VehicleRepo {
	return &VehicleRepo{pool: pool}
}

func scanVehicle(row pgx.Row) (*domain.Vehicle, error) {
	v := &domain.Vehicle{}
	err := row.Scan(
		&v.ID, &v.TenantID, &v.Name, &v.LicensePlate, &v.Type, &v.CapacityKg,
		&v.CapacityDescription, &v.PayloadKg, &v.VolumeM3,
		&v.LoadingLengthCm, &v.LoadingWidthCm, &v.LoadingHeightCm, &v.LicenseClass,
		&v.FuelType, &v.FuelConsumption, &v.OdometerKm, &v.CurrentOdometerKm,
		&v.HUDueDate, &v.UVVDueDate, &v.KmRateCents, &v.IsActive, &v.InMaintenance, &v.InUse,
		&v.Notes, &v.CreatedAt, &v.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func vehicleArgs(v *domain.Vehicle) []interface{} {
	return []interface{}{
		v.ID, v.TenantID, v.Name, nilIfEmpty(v.LicensePlate), v.Type, v.CapacityKg,
		nilIfEmpty(v.CapacityDescription), v.PayloadKg, v.VolumeM3,
		v.LoadingLengthCm, v.LoadingWidthCm, v.LoadingHeightCm, nilIfEmpty(v.LicenseClass),
		nilIfEmpty(v.FuelType), v.FuelConsumption, v.OdometerKm, v.HUDueDate, v.UVVDueDate,
		v.IsActive, v.InMaintenance, nilIfEmpty(v.Notes), v.KmRateCents,
	}
}

// Create inserts a new vehicle record.
func (r *VehicleRepo) Create(ctx context.Context, vehicle *domain.Vehicle) error {
	_, err := conn(ctx, r.pool).Exec(ctx, `
		INSERT INTO vehicles (
			id, tenant_id, name, license_plate, type, capacity_kg, capacity_description, payload_kg, volume_m3,
			loading_length_cm, loading_width_cm, loading_height_cm, license_class, fuel_type, fuel_consumption,
			odometer_km, hu_due_date, uvv_due_date, is_active, in_maintenance, notes, km_rate_cents
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17::text::date, $18::text::date, $19, $20, $21, $22)`,
		vehicleArgs(vehicle)...)
	if err != nil {
		return fmt.Errorf("vehicle_repo: create: %w", err)
	}
	return nil
}

// List returns all vehicles for a tenant.
func (r *VehicleRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Vehicle, error) {
	rows, err := conn(ctx, r.pool).Query(ctx,
		`SELECT `+vehicleColumns+` FROM vehicles v WHERE v.tenant_id = $1 ORDER BY v.name, v.id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("vehicle_repo: list: %w", err)
	}
	items, err := collect(rows, scanVehicle)
	if err != nil {
		return nil, fmt.Errorf("vehicle_repo: list: %w", err)
	}
	return items, nil
}

// GetByID retrieves a vehicle by its primary key within a tenant scope.
func (r *VehicleRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Vehicle, error) {
	v, err := scanVehicle(conn(ctx, r.pool).QueryRow(ctx,
		`SELECT `+vehicleColumns+` FROM vehicles v WHERE v.id = $1 AND v.tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrVehicleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("vehicle_repo: get_by_id: %w", err)
	}
	return v, nil
}

// Lock takes a row lock until the surrounding transaction ends.
func (r *VehicleRepo) Lock(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	var locked uuid.UUID
	err := conn(ctx, r.pool).QueryRow(ctx,
		`SELECT id FROM vehicles WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenantID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrVehicleNotFound
	}
	if err != nil {
		return fmt.Errorf("vehicle_repo: lock: %w", err)
	}
	return nil
}

// Update updates an existing vehicle record.
func (r *VehicleRepo) Update(ctx context.Context, vehicle *domain.Vehicle) error {
	tag, err := conn(ctx, r.pool).Exec(ctx, `
		UPDATE vehicles SET
			name = $3, license_plate = $4, type = $5, capacity_kg = $6, capacity_description = $7,
			payload_kg = $8, volume_m3 = $9, loading_length_cm = $10, loading_width_cm = $11,
			loading_height_cm = $12, license_class = $13, fuel_type = $14, fuel_consumption = $15,
			odometer_km = $16, hu_due_date = $17::text::date, uvv_due_date = $18::text::date,
			is_active = $19, in_maintenance = $20, notes = $21, km_rate_cents = $22, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2`, vehicleArgs(vehicle)...)
	if err != nil {
		return fmt.Errorf("vehicle_repo: update: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrVehicleNotFound
	}
	return nil
}

// Delete removes a vehicle; the foreign key keeps vehicles that have tours.
func (r *VehicleRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	tag, err := conn(ctx, r.pool).Exec(ctx, `DELETE FROM vehicles WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return domain.ErrVehicleHasTours
	}
	if err != nil {
		return fmt.Errorf("vehicle_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrVehicleNotFound
	}
	return nil
}

// Ensure interface compliance at compile time.
var _ domain.VehicleRepository = (*VehicleRepo)(nil)
