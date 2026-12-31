package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// ProofRepo implements domain.DeliveryProofRepository using PostgreSQL.
type ProofRepo struct {
	pool *pgxpool.Pool
}

// NewProofRepo creates a new ProofRepo.
func NewProofRepo(pool *pgxpool.Pool) *ProofRepo {
	return &ProofRepo{pool: pool}
}

// Create stores the proof; the database rejects a second one for the order.
func (r *ProofRepo) Create(ctx context.Context, p *domain.DeliveryProof) error {
	_, err := conn(ctx, r.pool).Exec(ctx, `
		INSERT INTO delivery_proofs (id, tenant_id, transport_order_id, recipient_name, delivered_at, damage_notes,
			signature_png, signature_sha256, delivered_by, delivered_by_email)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		p.ID, p.TenantID, p.OrderID, p.RecipientName, p.DeliveredAt, nilIfEmpty(p.Notes),
		p.SignaturePNG, p.SignatureSHA256, p.RecordedBy, p.RecordedByEmail)
	if err != nil {
		return fmt.Errorf("proof_repo: create: %w", err)
	}
	return nil
}

// GetByOrder returns the proof of an order.
func (r *ProofRepo) GetByOrder(ctx context.Context, orderID, tenantID uuid.UUID) (*domain.DeliveryProof, error) {
	p := &domain.DeliveryProof{}
	err := conn(ctx, r.pool).QueryRow(ctx, `
		SELECT id, tenant_id, transport_order_id, recipient_name, delivered_at, COALESCE(damage_notes, ''),
			signature_png, signature_sha256, delivered_by, delivered_by_email, created_at
		FROM delivery_proofs WHERE transport_order_id = $1 AND tenant_id = $2 AND signature_png IS NOT NULL`, orderID, tenantID).Scan(
		&p.ID, &p.TenantID, &p.OrderID, &p.RecipientName, &p.DeliveredAt, &p.Notes,
		&p.SignaturePNG, &p.SignatureSHA256, &p.RecordedBy, &p.RecordedByEmail, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrProofNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("proof_repo: get_by_order: %w", err)
	}
	return p, nil
}

// Ensure interface compliance at compile time.
var _ domain.DeliveryProofRepository = (*ProofRepo)(nil)
