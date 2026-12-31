package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// locationSelect reads places together with the state of their warehouse.
const locationSelect = `SELECT l.id, l.rack_id, l.zone_id, l.warehouse_id, l.tenant_id, l.code, l.barcode, l.level, l.bay,
		l.max_weight_kg, l.is_active, l.is_active AND COALESCE(w.is_active, TRUE), l.created_at
	FROM stock_locations l
	LEFT JOIN warehouses w ON w.id = l.warehouse_id AND w.tenant_id = l.tenant_id`

// LocationRepo implements domain.StockLocationRepository using PostgreSQL.
type LocationRepo struct {
	pool *pgxpool.Pool
}

// NewLocationRepo creates a new LocationRepo.
func NewLocationRepo(pool *pgxpool.Pool) *LocationRepo {
	return &LocationRepo{pool: pool}
}

// scanLocation scans a single stock_location row into a domain.StockLocation.
func scanLocation(row pgx.Row) (*domain.StockLocation, error) {
	l := &domain.StockLocation{}
	var barcode *string

	err := row.Scan(
		&l.ID, &l.RackID, &l.ZoneID, &l.WarehouseID, &l.TenantID,
		&l.Code, &barcode, &l.Level, &l.Bay,
		&l.MaxWeightKg, &l.Enabled, &l.IsActive, &l.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	if barcode != nil {
		l.Barcode = *barcode
	}
	return l, nil
}

// Create inserts a new stock location and scans back the generated fields.
func (r *LocationRepo) Create(ctx context.Context, location *domain.StockLocation) error {
	query := `
		INSERT INTO stock_locations (
			id, rack_id, zone_id, tenant_id, code, barcode, level, bay, max_weight_kg, is_active, warehouse_id
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
		) RETURNING id, created_at`

	err := r.pool.QueryRow(ctx, query,
		location.ID, location.RackID, location.ZoneID, location.TenantID,
		location.Code, nilIfEmpty(location.Barcode),
		location.Level, location.Bay, location.MaxWeightKg, location.Enabled, location.WarehouseID,
	).Scan(&location.ID, &location.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if strings.Contains(pgErr.ConstraintName, "code") {
				return domain.ErrDuplicateCode
			}
		}
		return fmt.Errorf("location_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a stock location by primary key scoped to a tenant.
func (r *LocationRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.StockLocation, error) {
	l, err := scanLocation(r.pool.QueryRow(ctx, locationSelect+` WHERE l.id = $1 AND l.tenant_id = $2`, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("location_repo: get_by_id: %w", err)
	}
	return l, nil
}

// List returns a paginated list of stock locations for a tenant plus total count.
func (r *LocationRepo) List(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*domain.StockLocation, int64, error) {
	offset := (page - 1) * perPage

	var total int64
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM stock_locations WHERE tenant_id = $1`, tenantID,
	).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("location_repo: list count: %w", err)
	}

	rows, err := r.pool.Query(ctx, locationSelect+` WHERE l.tenant_id = $1 ORDER BY l.code ASC LIMIT $2 OFFSET $3`, tenantID, perPage, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("location_repo: list query: %w", err)
	}
	defer rows.Close()

	var locations []*domain.StockLocation
	for rows.Next() {
		l, scanErr := scanLocation(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("location_repo: list scan: %w", scanErr)
		}
		locations = append(locations, l)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("location_repo: list rows: %w", err)
	}
	return locations, total, nil
}

// Update changes a stock location within its tenant boundary.
func (r *LocationRepo) Update(ctx context.Context, location *domain.StockLocation) error {
	query := `
		UPDATE stock_locations SET
			code = $3, barcode = $4, rack_id = $5, zone_id = $6,
			level = $7, bay = $8, max_weight_kg = $9, is_active = $10,
			warehouse_id = $11
		WHERE id = $1 AND tenant_id = $2
		RETURNING created_at`
	err := r.pool.QueryRow(ctx, query,
		location.ID, location.TenantID, location.Code, nilIfEmpty(location.Barcode),
		location.RackID, location.ZoneID, location.Level, location.Bay,
		location.MaxWeightKg, location.Enabled, location.WarehouseID,
	).Scan(&location.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "code") {
			return domain.ErrDuplicateCode
		}
		return fmt.Errorf("location_repo: update: %w", err)
	}
	return nil
}

// Directory returns every place with the names of rack, zone and warehouse.
func (r *LocationRepo) Directory(ctx context.Context, tenantID uuid.UUID) ([]*domain.DirectoryPlace, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT l.id, l.code, COALESCE(l.barcode, ''), l.level, l.bay, l.rack_id, COALESCE(k.name, ''),
			l.zone_id, COALESCE(z.name, ''), l.warehouse_id, COALESCE(w.name, ''), COALESCE(w.is_active, TRUE),
			l.is_active AND COALESCE(w.is_active, TRUE)
		FROM stock_locations l
		LEFT JOIN racks k ON k.id = l.rack_id AND k.tenant_id = l.tenant_id
		LEFT JOIN zones z ON z.id = l.zone_id AND z.tenant_id = l.tenant_id
		LEFT JOIN warehouses w ON w.id = l.warehouse_id AND w.tenant_id = l.tenant_id
		WHERE l.tenant_id = $1
		ORDER BY l.code`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("location_repo: directory: %w", err)
	}
	places, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.DirectoryPlace, error) {
		p := &domain.DirectoryPlace{}
		return p, row.Scan(&p.LocationID, &p.Code, &p.Barcode, &p.Level, &p.Bay, &p.RackID, &p.RackName,
			&p.ZoneID, &p.ZoneName, &p.WarehouseID, &p.WarehouseName, &p.WarehouseActive, &p.IsActive)
	})
	if err != nil {
		return nil, fmt.Errorf("location_repo: directory: %w", err)
	}
	return places, nil
}
