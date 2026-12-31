package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

const claimColumns = `
	id, policy_id, tenant_id, equipment_id, COALESCE(equipment_name, ''),
	project_id, COALESCE(project_name, ''), COALESCE(claim_number, ''), description, damage_type,
	damage_amount, claim_amount, approved_amount, paid_amount, status, incident_date::text, filed_at,
	resolved_at, COALESCE(notes, ''), COALESCE(insurer_notes, ''), COALESCE(rejection_reason, ''),
	created_by, created_at, updated_at`

type ClaimRepo struct {
	pool *pgxpool.Pool
}

func NewClaimRepo(pool *pgxpool.Pool) *ClaimRepo {
	return &ClaimRepo{pool: pool}
}

func scanClaim(row pgx.Row) (*domain.InsuranceClaim, error) {
	c := &domain.InsuranceClaim{}
	err := row.Scan(
		&c.ID, &c.PolicyID, &c.TenantID, &c.EquipmentID, &c.EquipmentName,
		&c.ProjectID, &c.ProjectName, &c.ClaimNumber, &c.Description, &c.DamageType,
		&c.DamageAmount, &c.ClaimAmount, &c.ApprovedAmount, &c.PaidAmount, &c.Status, &c.IncidentDate, &c.FiledAt,
		&c.ResolvedAt, &c.Notes, &c.InsurerNotes, &c.RejectionReason,
		&c.CreatedBy, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (r *ClaimRepo) Create(ctx context.Context, claim *domain.InsuranceClaim, event *domain.ClaimEvent) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		// The policy is part of the statement, so a claim can never point to another tenant's policy.
		err := tx.QueryRow(ctx, `
			INSERT INTO insurance_claims (
				id, policy_id, tenant_id, equipment_id, equipment_name, project_id, project_name,
				claim_number, description, damage_type, damage_amount, claim_amount, status,
				incident_date, notes, created_by
			)
			SELECT $1, p.id, p.tenant_id, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16
			FROM insurance_policies p WHERE p.id = $2 AND p.tenant_id = $3
			RETURNING filed_at, created_at, updated_at`,
			claim.ID, claim.PolicyID, claim.TenantID, claim.EquipmentID, nilIfEmpty(claim.EquipmentName),
			claim.ProjectID, nilIfEmpty(claim.ProjectName), nilIfEmpty(claim.ClaimNumber), claim.Description,
			claim.DamageType, claim.DamageAmount, claim.ClaimAmount, claim.Status,
			claim.IncidentDate, nilIfEmpty(claim.Notes), claim.CreatedBy,
		).Scan(&claim.FiledAt, &claim.CreatedAt, &claim.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPolicyNotFound
		}
		if err != nil {
			return fmt.Errorf("claim_repo: create: %w", err)
		}
		return insertEvent(ctx, tx, event)
	})
}

func insertEvent(ctx context.Context, tx pgx.Tx, event *domain.ClaimEvent) error {
	err := tx.QueryRow(ctx, `
		INSERT INTO insurance_claim_events (
			id, claim_id, tenant_id, from_status, to_status, amount, notes, changed_by, changed_by_email
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING changed_at`,
		event.ID, event.ClaimID, event.TenantID, nilIfEmpty(event.FromStatus), event.ToStatus,
		event.Amount, nilIfEmpty(event.Notes), event.ChangedBy, nilIfEmpty(event.ChangedByEmail),
	).Scan(&event.ChangedAt)
	if err != nil {
		return fmt.Errorf("claim_repo: insert event: %w", err)
	}
	return nil
}

func (r *ClaimRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InsuranceClaim, error) {
	query := fmt.Sprintf(`SELECT %s FROM insurance_claims WHERE id = $1 AND tenant_id = $2`, claimColumns)
	claim, err := scanClaim(r.pool.QueryRow(ctx, query, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrClaimNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("claim_repo: get_by_id: %w", err)
	}
	return claim, nil
}

func (r *ClaimRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.ClaimFilter) ([]*domain.InsuranceClaim, int64, error) {
	conditions := []string{"tenant_id = $1"}
	args := []interface{}{tenantID}
	if filter.PolicyID != nil {
		args = append(args, *filter.PolicyID)
		conditions = append(conditions, fmt.Sprintf("policy_id = $%d", len(args)))
	}
	if filter.Status != "" {
		args = append(args, filter.Status)
		conditions = append(conditions, fmt.Sprintf("status = $%d", len(args)))
	}
	where := strings.Join(conditions, " AND ")

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM insurance_claims WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("claim_repo: list count: %w", err)
	}

	limit, offset := pageRange(filter.Page, filter.PerPage)
	query := fmt.Sprintf(
		`SELECT %s FROM insurance_claims WHERE %s ORDER BY created_at DESC, id LIMIT $%d OFFSET $%d`,
		claimColumns, where, len(args)+1, len(args)+2,
	)
	rows, err := r.pool.Query(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("claim_repo: list query: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.InsuranceClaim, error) { return scanClaim(row) })
	if err != nil {
		return nil, 0, fmt.Errorf("claim_repo: list rows: %w", err)
	}
	return items, total, nil
}

func (r *ClaimRepo) Update(ctx context.Context, claim *domain.InsuranceClaim) error {
	err := r.pool.QueryRow(ctx, `
		UPDATE insurance_claims SET
			equipment_id = $4, equipment_name = $5, project_id = $6, project_name = $7,
			claim_number = $8, description = $9, damage_type = $10, damage_amount = $11,
			claim_amount = $12, incident_date = $13, notes = $14, insurer_notes = $15, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND status = $3
		RETURNING updated_at`,
		claim.ID, claim.TenantID, claim.Status,
		claim.EquipmentID, nilIfEmpty(claim.EquipmentName), claim.ProjectID, nilIfEmpty(claim.ProjectName),
		nilIfEmpty(claim.ClaimNumber), claim.Description, claim.DamageType, claim.DamageAmount,
		claim.ClaimAmount, claim.IncidentDate, nilIfEmpty(claim.Notes), nilIfEmpty(claim.InsurerNotes),
	).Scan(&claim.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrClaimChanged
	}
	if err != nil {
		return fmt.Errorf("claim_repo: update: %w", err)
	}
	return nil
}

func (r *ClaimRepo) ChangeStatus(ctx context.Context, claim *domain.InsuranceClaim, event *domain.ClaimEvent) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		// Only one of two simultaneous transitions finds the expected previous status.
		err := tx.QueryRow(ctx, `
			UPDATE insurance_claims SET
				status = $4, claim_amount = $5, approved_amount = $6, paid_amount = $7,
				rejection_reason = $8, resolved_at = $9, updated_at = NOW()
			WHERE id = $1 AND tenant_id = $2 AND status = $3
			RETURNING updated_at`,
			claim.ID, claim.TenantID, event.FromStatus, claim.Status,
			claim.ClaimAmount, claim.ApprovedAmount, claim.PaidAmount,
			nilIfEmpty(claim.RejectionReason), claim.ResolvedAt,
		).Scan(&claim.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrClaimChanged
		}
		if err != nil {
			return fmt.Errorf("claim_repo: change status: %w", err)
		}
		return insertEvent(ctx, tx, event)
	})
}

func (r *ClaimRepo) History(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) ([]*domain.ClaimEvent, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, claim_id, tenant_id, COALESCE(from_status, ''), to_status, amount, COALESCE(notes, ''),
			changed_by, COALESCE(changed_by_email, ''), changed_at
		FROM insurance_claim_events WHERE claim_id = $1 AND tenant_id = $2 ORDER BY changed_at, id`, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("claim_repo: history query: %w", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.ClaimEvent, error) {
		e := &domain.ClaimEvent{}
		return e, row.Scan(&e.ID, &e.ClaimID, &e.TenantID, &e.FromStatus, &e.ToStatus, &e.Amount, &e.Notes,
			&e.ChangedBy, &e.ChangedByEmail, &e.ChangedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("claim_repo: history rows: %w", err)
	}
	return events, nil
}
