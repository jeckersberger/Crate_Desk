package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

// Dates are read as text: pgx cannot scan the binary DATE format into a string.
const policyColumns = `
	id, tenant_id, name, COALESCE(provider, ''), COALESCE(policy_number, ''), coverage_type,
	coverage_amount, deductible, premium, start_date::text, end_date::text,
	is_active, COALESCE(notes, ''), created_at, updated_at`

type PolicyRepo struct {
	pool *pgxpool.Pool
}

func NewPolicyRepo(pool *pgxpool.Pool) *PolicyRepo {
	return &PolicyRepo{pool: pool}
}

func scanPolicy(row pgx.Row) (*domain.InsurancePolicy, error) {
	p := &domain.InsurancePolicy{}
	err := row.Scan(
		&p.ID, &p.TenantID, &p.Name, &p.Provider, &p.PolicyNumber, &p.CoverageType,
		&p.CoverageAmount, &p.Deductible, &p.Premium, &p.StartDate, &p.EndDate,
		&p.IsActive, &p.Notes, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (r *PolicyRepo) Create(ctx context.Context, policy *domain.InsurancePolicy) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO insurance_policies (
			id, tenant_id, name, provider, policy_number, coverage_type,
			coverage_amount, deductible, premium, start_date, end_date,
			is_active, notes
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING created_at, updated_at`,
		policy.ID, policy.TenantID, policy.Name,
		nilIfEmpty(policy.Provider), nilIfEmpty(policy.PolicyNumber),
		policy.CoverageType, policy.CoverageAmount, policy.Deductible, policy.Premium,
		policy.StartDate, policy.EndDate, policy.IsActive, nilIfEmpty(policy.Notes),
	).Scan(&policy.CreatedAt, &policy.UpdatedAt)
	if err != nil {
		return fmt.Errorf("policy_repo: create: %w", err)
	}
	return nil
}

func (r *PolicyRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InsurancePolicy, error) {
	query := fmt.Sprintf(`SELECT %s FROM insurance_policies WHERE id = $1 AND tenant_id = $2`, policyColumns)
	policy, err := scanPolicy(r.pool.QueryRow(ctx, query, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrPolicyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("policy_repo: get_by_id: %w", err)
	}
	return policy, nil
}

func (r *PolicyRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.PolicyFilter) ([]*domain.InsurancePolicy, int64, error) {
	var total int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM insurance_policies WHERE tenant_id = $1`, tenantID).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("policy_repo: list count: %w", err)
	}

	limit, offset := pageRange(filter.Page, filter.PerPage)
	query := fmt.Sprintf(
		`SELECT %s FROM insurance_policies WHERE tenant_id = $1 ORDER BY created_at DESC, id LIMIT $2 OFFSET $3`,
		policyColumns,
	)
	rows, err := r.pool.Query(ctx, query, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("policy_repo: list query: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.InsurancePolicy, error) { return scanPolicy(row) })
	if err != nil {
		return nil, 0, fmt.Errorf("policy_repo: list rows: %w", err)
	}
	return items, total, nil
}

func (r *PolicyRepo) Update(ctx context.Context, policy *domain.InsurancePolicy) error {
	err := r.pool.QueryRow(ctx, `
		UPDATE insurance_policies SET
			name = $3, provider = $4, policy_number = $5, coverage_type = $6,
			coverage_amount = $7, deductible = $8, premium = $9,
			start_date = $10, end_date = $11, is_active = $12, notes = $13,
			updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2
		RETURNING updated_at`,
		policy.ID, policy.TenantID,
		policy.Name, nilIfEmpty(policy.Provider), nilIfEmpty(policy.PolicyNumber),
		policy.CoverageType, policy.CoverageAmount, policy.Deductible, policy.Premium,
		policy.StartDate, policy.EndDate, policy.IsActive, nilIfEmpty(policy.Notes),
	).Scan(&policy.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrPolicyNotFound
	}
	if err != nil {
		return fmt.Errorf("policy_repo: update: %w", err)
	}
	return nil
}

// Summary counts a policy as active when it is not switched off and today lies in its term.
// A claim belongs to the year of its incident, or of its report when no incident date is known.
func (r *PolicyRepo) Summary(ctx context.Context, tenantID uuid.UUID, today string) (*domain.Summary, error) {
	s := &domain.Summary{}
	err := r.pool.QueryRow(ctx, `
		WITH policies AS (
			SELECT id, premium, end_date,
				is_active AND COALESCE(start_date <= $2::date, TRUE) AND COALESCE(end_date >= $2::date, TRUE) AS running,
				is_active AND COALESCE(end_date < $2::date, FALSE) AS expired
			FROM insurance_policies WHERE tenant_id = $1
		), claims AS (
			SELECT status, damage_amount, approved_amount, paid_amount,
				date_part('year', COALESCE(incident_date, (filed_at AT TIME ZONE 'Europe/Berlin')::date)) = date_part('year', $2::date) AS this_year,
				date_part('year', resolved_at AT TIME ZONE 'Europe/Berlin') = date_part('year', $2::date) AS resolved_this_year
			FROM insurance_claims WHERE tenant_id = $1
		)
		SELECT
			(SELECT COUNT(*) FROM policies),
			(SELECT COUNT(*) FROM policies WHERE running),
			(SELECT COUNT(*) FROM policies WHERE running AND end_date <= $2::date + $3::int),
			(SELECT COUNT(*) FROM policies WHERE expired),
			(SELECT COALESCE(SUM(premium), 0)::bigint FROM policies WHERE running),
			(SELECT COUNT(DISTINCT e.equipment_id) FROM insured_equipment e JOIN policies p ON p.id = e.policy_id
				WHERE e.tenant_id = $1 AND p.running),
			(SELECT COUNT(*) FROM claims WHERE status NOT IN ('closed', 'rejected')),
			(SELECT COUNT(*) FROM claims WHERE status = 'reported'),
			(SELECT COUNT(*) FROM claims WHERE this_year),
			(SELECT COALESCE(SUM(damage_amount), 0)::bigint FROM claims WHERE this_year),
			(SELECT COALESCE(SUM(approved_amount), 0)::bigint FROM claims WHERE status = 'claim_approved'),
			(SELECT COALESCE(SUM(paid_amount), 0)::bigint FROM claims WHERE status = 'closed' AND resolved_this_year)`,
		tenantID, today, domain.ExpiryWarningDays,
	).Scan(
		&s.PoliciesTotal, &s.PoliciesActive, &s.PoliciesExpiring, &s.PoliciesExpired, &s.AnnualPremium,
		&s.InsuredEquipment, &s.ClaimsOpen, &s.ClaimsReported, &s.ClaimsThisYear, &s.DamageThisYear,
		&s.ApprovedOutstanding, &s.PaidThisYear,
	)
	if err != nil {
		return nil, fmt.Errorf("policy_repo: summary: %w", err)
	}
	return s, nil
}
