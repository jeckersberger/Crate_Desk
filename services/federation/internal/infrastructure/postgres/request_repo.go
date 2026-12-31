package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

const requestSelect = `
	SELECT r.id, r.tenant_id, r.partner_id, COALESCE(p.partner_name, ''),
		r.item_description, r.quantity, r.equipment_id, r.project_id, r.project_name, r.status,
		COALESCE(to_char(r.start_date, 'YYYY-MM-DD'), ''), COALESCE(to_char(r.end_date, 'YYYY-MM-DD'), ''),
		r.total_cost, COALESCE(r.notes, ''), r.revision, r.requested_by, r.created_at, r.updated_at
	FROM federation_requests r
	LEFT JOIN federation_partners p ON p.id = r.partner_id AND p.tenant_id = r.tenant_id`

// RequestRepo implements domain.FederationRequestRepository using PostgreSQL.
type RequestRepo struct {
	pool *pgxpool.Pool
}

// NewRequestRepo creates a new RequestRepo.
func NewRequestRepo(pool *pgxpool.Pool) *RequestRepo {
	return &RequestRepo{pool: pool}
}

func scanRequest(row pgx.Row) (*domain.FederationRequest, error) {
	r := &domain.FederationRequest{}
	err := row.Scan(
		&r.ID, &r.TenantID, &r.PartnerID, &r.PartnerName,
		&r.ItemDescription, &r.Quantity, &r.EquipmentID, &r.ProjectID, &r.ProjectName, &r.Status,
		&r.StartDate, &r.EndDate, &r.TotalCost, &r.Notes, &r.Revision,
		&r.RequestedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	return r, err
}

func insertEvent(ctx context.Context, tx pgx.Tx, tenantID, requestID uuid.UUID, e *domain.RequestEvent) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO federation_request_events (id, tenant_id, request_id, from_status, to_status, note, actor_id, actor_name)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		e.ID, tenantID, requestID, e.FromStatus, e.ToStatus, e.Note, e.ActorID, e.ActorName)
	return err
}

// Create inserts a sub-rental and its first history entry in one transaction.
func (r *RequestRepo) Create(ctx context.Context, req *domain.FederationRequest, event *domain.RequestEvent) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO federation_requests (
				id, tenant_id, partner_id, item_description, quantity, project_id, project_name,
				status, start_date, end_date, total_cost, notes, requested_by, equipment_id
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::text::date, $10::text::date, $11, $12, $13, $14)`,
			req.ID, req.TenantID, req.PartnerID, req.ItemDescription, req.Quantity, req.ProjectID, req.ProjectName,
			req.Status, req.StartDate, req.EndDate, req.TotalCost, nilIfEmpty(req.Notes), req.RequestedBy, req.EquipmentID,
		); err != nil {
			return err
		}
		return insertEvent(ctx, tx, req.TenantID, req.ID, event)
	})
	if err != nil {
		return fmt.Errorf("request_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a sub-rental and its history within a tenant scope.
func (r *RequestRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.FederationRequest, error) {
	req, err := scanRequest(r.pool.QueryRow(ctx, requestSelect+` WHERE r.id = $1 AND r.tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrRequestNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("request_repo: get_by_id: %w", err)
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, from_status, to_status, note, actor_id, actor_name, created_at
		FROM federation_request_events WHERE request_id = $1 AND tenant_id = $2
		ORDER BY created_at, id`, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("request_repo: events query: %w", err)
	}
	req.Events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.RequestEvent, error) {
		var e domain.RequestEvent
		err := row.Scan(&e.ID, &e.FromStatus, &e.ToStatus, &e.Note, &e.ActorID, &e.ActorName, &e.CreatedAt)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("request_repo: events rows: %w", err)
	}
	return req, nil
}

// List returns a filtered, paginated list of sub-rentals plus the total count.
func (r *RequestRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.RequestFilter) ([]*domain.FederationRequest, int64, error) {
	const where = ` WHERE r.tenant_id = $1
		AND ($2::uuid IS NULL OR r.partner_id = $2)
		AND ($3::uuid IS NULL OR r.project_id = $3)
		AND ($4::text IS NULL OR r.status = $4)`
	args := []any{tenantID, filter.PartnerID, filter.ProjectID, filter.Status}

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM federation_requests r`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("request_repo: list count: %w", err)
	}
	rows, err := r.pool.Query(ctx, requestSelect+where+` ORDER BY r.created_at DESC, r.id LIMIT $5 OFFSET $6`,
		append(args, filter.PerPage, (filter.Page-1)*filter.PerPage)...)
	if err != nil {
		return nil, 0, fmt.Errorf("request_repo: list query: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.FederationRequest, error) { return scanRequest(row) })
	if err != nil {
		return nil, 0, fmt.Errorf("request_repo: list rows: %w", err)
	}
	return items, total, nil
}

// Update stores a sub-rental if nobody changed it since it was read.
func (r *RequestRepo) Update(ctx context.Context, req *domain.FederationRequest, event *domain.RequestEvent) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE federation_requests SET
				partner_id = $4, item_description = $5, quantity = $6, project_id = $7, project_name = $8,
				status = $9, start_date = NULLIF($10::text, '')::date, end_date = NULLIF($11::text, '')::date,
				total_cost = $12, notes = $13, equipment_id = $14, revision = revision + 1, updated_at = NOW()
			WHERE id = $1 AND tenant_id = $2 AND revision = $3
			RETURNING revision, updated_at`,
			req.ID, req.TenantID, req.Revision,
			req.PartnerID, req.ItemDescription, req.Quantity, req.ProjectID, req.ProjectName,
			req.Status, req.StartDate, req.EndDate, req.TotalCost, nilIfEmpty(req.Notes), req.EquipmentID,
		).Scan(&req.Revision, &req.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrRevisionConflict
		}
		if err != nil || event == nil {
			return err
		}
		return insertEvent(ctx, tx, req.TenantID, req.ID, event)
	})
	if err != nil {
		return fmt.Errorf("request_repo: update: %w", err)
	}
	return nil
}

// Ensure interface compliance at compile time.
var _ domain.FederationRequestRepository = (*RequestRepo)(nil)
