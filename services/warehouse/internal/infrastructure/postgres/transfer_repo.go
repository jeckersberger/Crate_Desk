package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// transferColumns lists all columns of the warehouse_transfers table.
const transferColumns = `id, tenant_id, from_warehouse_id, to_warehouse_id, status,
	notes, scheduled_at, shipped_at, completed_at, created_by, created_at, updated_at`

// transferItemColumns lists all columns of the warehouse_transfer_items table.
const transferItemColumns = `id, transfer_id, equipment_id, quantity, notes`

// TransferRepo implements domain.TransferRepository using PostgreSQL.
type TransferRepo struct {
	pool *pgxpool.Pool
}

// NewTransferRepo creates a new TransferRepo.
func NewTransferRepo(pool *pgxpool.Pool) *TransferRepo {
	return &TransferRepo{pool: pool}
}

// scanTransfer scans a single warehouse_transfers row into a domain.WarehouseTransfer.
func scanTransfer(row pgx.Row) (*domain.WarehouseTransfer, error) {
	t := &domain.WarehouseTransfer{}
	var notes *string

	err := row.Scan(
		&t.ID, &t.TenantID, &t.FromWarehouseID, &t.ToWarehouseID, &t.Status,
		&notes, &t.ScheduledAt, &t.ShippedAt, &t.CompletedAt,
		&t.CreatedBy, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	if notes != nil {
		t.Notes = *notes
	}
	return t, nil
}

// scanTransferItem scans a single warehouse_transfer_items row.
func scanTransferItem(row pgx.Row) (*domain.WarehouseTransferItem, error) {
	item := &domain.WarehouseTransferItem{}
	var notes *string

	err := row.Scan(
		&item.ID, &item.TransferID, &item.EquipmentID, &item.Quantity, &notes,
	)
	if err != nil {
		return nil, err
	}
	if notes != nil {
		item.Notes = *notes
	}
	return item, nil
}

// Create inserts a new transfer and its items inside a single transaction.
func (r *TransferRepo) Create(ctx context.Context, transfer *domain.WarehouseTransfer, items []*domain.WarehouseTransferItem) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("transfer_repo: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	transferQuery := `
		INSERT INTO warehouse_transfers (
			id, tenant_id, from_warehouse_id, to_warehouse_id, status,
			notes, scheduled_at, created_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING created_at, updated_at`

	err = tx.QueryRow(ctx, transferQuery,
		transfer.ID, transfer.TenantID, transfer.FromWarehouseID, transfer.ToWarehouseID,
		transfer.Status, nilIfEmpty(transfer.Notes), transfer.ScheduledAt, transfer.CreatedBy,
	).Scan(&transfer.CreatedAt, &transfer.UpdatedAt)
	if err != nil {
		return fmt.Errorf("transfer_repo: create transfer: %w", err)
	}

	itemQuery := `
		INSERT INTO warehouse_transfer_items (id, transfer_id, equipment_id, quantity, notes)
		VALUES ($1, $2, $3, $4, $5)`

	for _, item := range items {
		item.TransferID = transfer.ID
		_, err = tx.Exec(ctx, itemQuery,
			item.ID, item.TransferID, item.EquipmentID, item.Quantity, nilIfEmpty(item.Notes),
		)
		if err != nil {
			return fmt.Errorf("transfer_repo: create item: %w", err)
		}
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("transfer_repo: commit: %w", err)
	}
	return nil
}

// GetByID retrieves a transfer with its items by primary key scoped to a tenant.
func (r *TransferRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.WarehouseTransferWithItems, error) {
	query := fmt.Sprintf(`SELECT %s FROM warehouse_transfers WHERE id = $1 AND tenant_id = $2`, transferColumns)
	t, err := scanTransfer(r.pool.QueryRow(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("transfer_repo: get_by_id: %w", err)
	}

	// Fetch items.
	itemQuery := fmt.Sprintf(`SELECT %s FROM warehouse_transfer_items WHERE transfer_id = $1 ORDER BY id`, transferItemColumns)
	rows, err := r.pool.Query(ctx, itemQuery, id)
	if err != nil {
		return nil, fmt.Errorf("transfer_repo: get items: %w", err)
	}
	defer rows.Close()

	var items []*domain.WarehouseTransferItem
	for rows.Next() {
		item, scanErr := scanTransferItem(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("transfer_repo: scan item: %w", scanErr)
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("transfer_repo: item rows: %w", err)
	}

	return &domain.WarehouseTransferWithItems{
		WarehouseTransfer: t,
		Items:             items,
	}, nil
}

// List returns all transfers for a tenant ordered by creation date descending.
func (r *TransferRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.WarehouseTransfer, error) {
	query := fmt.Sprintf(
		`SELECT %s FROM warehouse_transfers WHERE tenant_id = $1 ORDER BY created_at DESC`,
		transferColumns,
	)

	rows, err := r.pool.Query(ctx, query, tenantID)
	if err != nil {
		return nil, fmt.Errorf("transfer_repo: list query: %w", err)
	}
	defer rows.Close()

	var transfers []*domain.WarehouseTransfer
	for rows.Next() {
		t := &domain.WarehouseTransfer{}
		var notes *string
		scanErr := rows.Scan(
			&t.ID, &t.TenantID, &t.FromWarehouseID, &t.ToWarehouseID, &t.Status,
			&notes, &t.ScheduledAt, &t.ShippedAt, &t.CompletedAt,
			&t.CreatedBy, &t.CreatedAt, &t.UpdatedAt,
		)
		if scanErr != nil {
			return nil, fmt.Errorf("transfer_repo: list scan: %w", scanErr)
		}
		if notes != nil {
			t.Notes = *notes
		}
		transfers = append(transfers, t)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("transfer_repo: list rows: %w", err)
	}
	return transfers, nil
}

// Complete marks a transfer as completed, setting the completed_at timestamp.
func (r *TransferRepo) Complete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.WarehouseTransfer, error) {
	now := time.Now()
	query := fmt.Sprintf(`
		UPDATE warehouse_transfers
		SET status = $1, completed_at = $2, updated_at = $2
		WHERE id = $3 AND tenant_id = $4 AND status NOT IN ('completed', 'cancelled')
		RETURNING %s`, transferColumns)

	t, err := scanTransfer(r.pool.QueryRow(ctx, query, domain.TransferStatusCompleted, now, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("transfer_repo: complete: %w", err)
	}
	return t, nil
}

// Ensure interface compliance at compile time.
var _ domain.TransferRepository = (*TransferRepo)(nil)
