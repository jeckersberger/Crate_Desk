package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// bundleColumns lists all columns of the equipment_bundles table.
const bundleColumns = `id, tenant_id, name, description, category_id, is_active, created_at, updated_at, shop_visible, shop_description`

// BundleRepo implements domain.BundleRepository using PostgreSQL.
type BundleRepo struct {
	pool *pgxpool.Pool
}

// NewBundleRepo creates a new BundleRepo.
func NewBundleRepo(pool *pgxpool.Pool) *BundleRepo {
	return &BundleRepo{pool: pool}
}

// scanBundle scans a single equipment_bundles row into a domain.Bundle.
func scanBundle(row pgx.Row) (*domain.Bundle, error) {
	b := &domain.Bundle{}
	var description *string

	err := row.Scan(
		&b.ID, &b.TenantID, &b.Name, &description,
		&b.CategoryID, &b.IsActive, &b.CreatedAt, &b.UpdatedAt,
		&b.ShopVisible, &b.ShopDescription,
	)
	if err != nil {
		return nil, err
	}

	if description != nil {
		b.Description = *description
	}
	return b, nil
}

// Create inserts a new bundle and scans back the generated fields.
func (r *BundleRepo) Create(ctx context.Context, bundle *domain.Bundle) error {
	query := `
		INSERT INTO equipment_bundles (
			id, tenant_id, name, description, category_id, is_active, shop_visible, shop_description
		)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8
		WHERE $5::uuid IS NULL OR EXISTS (
			SELECT 1 FROM categories WHERE id = $5 AND tenant_id = $2
		)
		RETURNING id, created_at, updated_at`

	err := r.pool.QueryRow(ctx, query,
		bundle.ID, bundle.TenantID, bundle.Name,
		nilIfEmpty(bundle.Description), bundle.CategoryID,
		bundle.IsActive, bundle.ShopVisible, bundle.ShopDescription,
	).Scan(&bundle.ID, &bundle.CreatedAt, &bundle.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		return fmt.Errorf("bundle_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a bundle by primary key scoped to a tenant, including its items.
func (r *BundleRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Bundle, error) {
	query := fmt.Sprintf(`SELECT %s FROM equipment_bundles WHERE id = $1 AND tenant_id = $2`, bundleColumns)
	b, err := scanBundle(r.pool.QueryRow(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("bundle_repo: get_by_id: %w", err)
	}

	// Eager-load items.
	items, err := r.GetItems(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("bundle_repo: get_by_id items: %w", err)
	}
	b.Items = items

	return b, nil
}

// List returns all bundles for a tenant.
func (r *BundleRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Bundle, error) {
	query := fmt.Sprintf(
		`SELECT %s FROM equipment_bundles WHERE tenant_id = $1 ORDER BY name ASC`,
		bundleColumns,
	)

	rows, err := r.pool.Query(ctx, query, tenantID)
	if err != nil {
		return nil, fmt.Errorf("bundle_repo: list query: %w", err)
	}
	defer rows.Close()

	var bundles []*domain.Bundle
	for rows.Next() {
		b, scanErr := scanBundle(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("bundle_repo: list scan: %w", scanErr)
		}
		bundles = append(bundles, b)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("bundle_repo: list rows: %w", err)
	}
	return bundles, nil
}

// Update modifies an existing bundle.
func (r *BundleRepo) Update(ctx context.Context, bundle *domain.Bundle) error {
	query := `
		UPDATE equipment_bundles SET
			name = $3, description = $4, category_id = $5, is_active = $6,
			shop_visible = $7, shop_description = $8,
			updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2
			AND ($5::uuid IS NULL OR EXISTS (
				SELECT 1 FROM categories WHERE id = $5 AND tenant_id = $2
			))
		RETURNING updated_at`

	err := r.pool.QueryRow(ctx, query,
		bundle.ID, bundle.TenantID,
		bundle.Name, nilIfEmpty(bundle.Description),
		bundle.CategoryID, bundle.IsActive, bundle.ShopVisible, bundle.ShopDescription,
	).Scan(&bundle.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		return fmt.Errorf("bundle_repo: update: %w", err)
	}
	return nil
}

// Delete removes a bundle by primary key scoped to a tenant.
func (r *BundleRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM equipment_bundles WHERE id = $1 AND tenant_id = $2`,
		id, tenantID,
	)
	if err != nil {
		return fmt.Errorf("bundle_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// AddItem inserts a new bundle item linking an equipment type to a bundle.
func (r *BundleRepo) AddItem(ctx context.Context, item *domain.BundleItem) error {
	query := `
		INSERT INTO equipment_bundle_items (
			id, bundle_id, equipment_type_id, quantity, is_optional, notes, sort_order
		)
		SELECT $1, b.id, et.id, $4, $5, $6, $7
		FROM equipment_bundles b
		JOIN equipment_types et ON et.id = $3 AND et.tenant_id = b.tenant_id
		WHERE b.id = $2
		RETURNING id`

	err := r.pool.QueryRow(ctx, query,
		item.ID, item.BundleID, item.EquipmentTypeID,
		item.Quantity, item.IsOptional,
		nilIfEmpty(item.Notes), item.SortOrder,
	).Scan(&item.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		return fmt.Errorf("bundle_repo: add_item: %w", err)
	}
	return nil
}

// RemoveItem deletes a bundle item by its ID, scoped to a tenant via the equipment_bundles table.
func (r *BundleRepo) RemoveItem(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, bundleID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM equipment_bundle_items WHERE id = $1 AND bundle_id = $3 AND bundle_id IN (SELECT id FROM equipment_bundles WHERE tenant_id = $2)`,
		id, tenantID, bundleID,
	)
	if err != nil {
		return fmt.Errorf("bundle_repo: remove_item: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// GetItems returns all items in a bundle, scoped to a tenant.
func (r *BundleRepo) GetItems(ctx context.Context, bundleID uuid.UUID, tenantID uuid.UUID) ([]*domain.BundleItem, error) {
	query := `
		SELECT bi.id, bi.bundle_id, bi.equipment_type_id, et.name, bi.quantity, bi.is_optional, bi.notes, bi.sort_order
		FROM equipment_bundle_items bi
		JOIN equipment_bundles b ON b.id = bi.bundle_id
		JOIN equipment_types et ON et.id = bi.equipment_type_id AND et.tenant_id = b.tenant_id
		WHERE bi.bundle_id = $1 AND b.tenant_id = $2
		ORDER BY bi.sort_order ASC`

	rows, err := r.pool.Query(ctx, query, bundleID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("bundle_repo: get_items query: %w", err)
	}
	defer rows.Close()

	var items []*domain.BundleItem
	for rows.Next() {
		item := &domain.BundleItem{}
		var notes *string
		scanErr := rows.Scan(
			&item.ID, &item.BundleID, &item.EquipmentTypeID, &item.EquipmentTypeName,
			&item.Quantity, &item.IsOptional, &notes, &item.SortOrder,
		)
		if scanErr != nil {
			return nil, fmt.Errorf("bundle_repo: get_items scan: %w", scanErr)
		}
		if notes != nil {
			item.Notes = *notes
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("bundle_repo: get_items rows: %w", err)
	}
	return items, nil
}
