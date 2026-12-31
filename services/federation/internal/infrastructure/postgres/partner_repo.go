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

const partnerColumns = `
	id, tenant_id, partner_name, contact_name, email, phone, address,
	COALESCE(partner_url, ''), status, COALESCE(notes, ''), created_at, updated_at`

// PartnerRepo implements domain.FederationPartnerRepository using PostgreSQL.
type PartnerRepo struct {
	pool *pgxpool.Pool
}

// NewPartnerRepo creates a new PartnerRepo.
func NewPartnerRepo(pool *pgxpool.Pool) *PartnerRepo {
	return &PartnerRepo{pool: pool}
}

func scanPartner(row pgx.Row) (*domain.FederationPartner, error) {
	p := &domain.FederationPartner{}
	err := row.Scan(
		&p.ID, &p.TenantID, &p.PartnerName, &p.ContactName, &p.Email, &p.Phone, &p.Address,
		&p.PartnerURL, &p.Status, &p.Notes, &p.CreatedAt, &p.UpdatedAt,
	)
	return p, err
}

// Create inserts a new partner company.
func (r *PartnerRepo) Create(ctx context.Context, p *domain.FederationPartner) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO federation_partners (
			id, tenant_id, partner_name, contact_name, email, phone, address, partner_url, status, notes
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING created_at, updated_at`,
		p.ID, p.TenantID, p.PartnerName, p.ContactName, p.Email, p.Phone, p.Address,
		nilIfEmpty(p.PartnerURL), p.Status, nilIfEmpty(p.Notes),
	).Scan(&p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("partner_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a partner company within a tenant scope.
func (r *PartnerRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.FederationPartner, error) {
	p, err := scanPartner(r.pool.QueryRow(ctx,
		`SELECT `+partnerColumns+` FROM federation_partners WHERE id = $1 AND tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrPartnerNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("partner_repo: get_by_id: %w", err)
	}
	return p, nil
}

// List returns a filtered, paginated list of partner companies plus the total count.
func (r *PartnerRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.PartnerFilter) ([]*domain.FederationPartner, int64, error) {
	const where = ` FROM federation_partners WHERE tenant_id = $1 AND ($2::text IS NULL OR status = $2)`

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+where, tenantID, filter.Status).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("partner_repo: list count: %w", err)
	}
	rows, err := r.pool.Query(ctx,
		`SELECT `+partnerColumns+where+` ORDER BY lower(partner_name), id LIMIT $3 OFFSET $4`,
		tenantID, filter.Status, filter.PerPage, (filter.Page-1)*filter.PerPage)
	if err != nil {
		return nil, 0, fmt.Errorf("partner_repo: list query: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.FederationPartner, error) { return scanPartner(row) })
	if err != nil {
		return nil, 0, fmt.Errorf("partner_repo: list rows: %w", err)
	}
	return items, total, nil
}

// Update replaces the editable data of a partner company.
func (r *PartnerRepo) Update(ctx context.Context, p *domain.FederationPartner) error {
	err := r.pool.QueryRow(ctx, `
		UPDATE federation_partners SET
			partner_name = $3, contact_name = $4, email = $5, phone = $6, address = $7,
			partner_url = $8, status = $9, notes = $10, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2
		RETURNING updated_at`,
		p.ID, p.TenantID, p.PartnerName, p.ContactName, p.Email, p.Phone, p.Address,
		nilIfEmpty(p.PartnerURL), p.Status, nilIfEmpty(p.Notes),
	).Scan(&p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrPartnerNotFound
	}
	if err != nil {
		return fmt.Errorf("partner_repo: update: %w", err)
	}
	return nil
}

// nilIfEmpty returns nil if the string is empty, otherwise a pointer to it.
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Ensure interface compliance at compile time.
var _ domain.FederationPartnerRepository = (*PartnerRepo)(nil)
