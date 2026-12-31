package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// Die Spalten tier2_*, tier3_*, qty_discount_* und season_surcharge_pct sind
// seit Migration 025 nur noch Altbestand und werden nicht mehr gelesen.
const priceRuleSelect = `
	SELECT r.id, r.tenant_id, r.equipment_id, r.category_id, COALESCE(e.name, c.name, ''),
		r.base_price_day, r.base_price_week, r.use_company_factors, r.tiers, r.quantity_tiers,
		r.season_start, r.season_end, r.season_adjust_bp,
		COALESCE(r.is_active, TRUE), r.created_at, r.updated_at
	FROM price_rules r
	LEFT JOIN equipment e ON e.id = r.equipment_id AND e.tenant_id = r.tenant_id
	LEFT JOIN categories c ON c.id = r.category_id AND c.tenant_id = r.tenant_id AND r.equipment_id IS NULL`

// PriceRuleRepo implements domain.PriceRuleRepository using PostgreSQL.
type PriceRuleRepo struct {
	pool *pgxpool.Pool
}

// NewPriceRuleRepo creates a new PriceRuleRepo.
func NewPriceRuleRepo(pool *pgxpool.Pool) *PriceRuleRepo {
	return &PriceRuleRepo{pool: pool}
}

func scanPriceRule(row pgx.Row) (*domain.PriceRule, error) {
	r := &domain.PriceRule{}
	err := row.Scan(
		&r.ID, &r.TenantID, &r.EquipmentID, &r.CategoryID, &r.TargetName,
		&r.BasePriceDay, &r.BasePriceWeek, &r.UseCompanyFactors, &r.Tiers, &r.QuantityTiers,
		&r.SeasonStart, &r.SeasonEnd, &r.SeasonAdjustBP,
		&r.IsActive, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrPriceRuleNotFound
	}
	return r, err
}

func queryPriceRules(ctx context.Context, db rowQuerier, query string, args ...any) ([]*domain.PriceRule, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.PriceRule, error) { return scanPriceRule(row) })
}

type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Create inserts a new price rule.
func (repo *PriceRuleRepo) Create(ctx context.Context, rule *domain.PriceRule) error {
	return repo.write(ctx, rule, `
		INSERT INTO price_rules (
			id, tenant_id, equipment_id, category_id, base_price_day, base_price_week,
			use_company_factors, tiers, quantity_tiers, season_start, season_end, season_adjust_bp, is_active
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING created_at, updated_at`)
}

// Update modifies an existing price rule.
func (repo *PriceRuleRepo) Update(ctx context.Context, rule *domain.PriceRule) error {
	return repo.write(ctx, rule, `
		UPDATE price_rules SET
			equipment_id = $3, category_id = $4, base_price_day = $5, base_price_week = $6,
			use_company_factors = $7, tiers = $8, quantity_tiers = $9,
			season_start = $10, season_end = $11, season_adjust_bp = $12, is_active = $13,
			updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2
		RETURNING created_at, updated_at`)
}

func (repo *PriceRuleRepo) write(ctx context.Context, rule *domain.PriceRule, statement string) error {
	return pgx.BeginFunc(ctx, repo.pool, func(tx pgx.Tx) error {
		// Zwei gleichzeitige Anfragen dürfen nicht beide eine Regel anlegen.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('price_rules:' || $1::text, 0))`, rule.TenantID); err != nil {
			return fmt.Errorf("price_rule_repo: lock: %w", err)
		}
		err := tx.QueryRow(ctx, `
			SELECT name FROM equipment WHERE id = $2 AND tenant_id = $1 AND loan_id IS NULL
			UNION ALL
			SELECT name FROM categories WHERE id = $3 AND tenant_id = $1`,
			rule.TenantID, rule.EquipmentID, rule.CategoryID,
		).Scan(&rule.TargetName)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPriceTarget
		}
		if err != nil {
			return fmt.Errorf("price_rule_repo: target: %w", err)
		}
		if rule.IsActive {
			var exists bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM price_rules
					WHERE tenant_id = $1 AND id <> $2 AND COALESCE(is_active, TRUE)
					  AND (equipment_id = $3 OR (equipment_id IS NULL AND category_id = $4)))`,
				rule.TenantID, rule.ID, rule.EquipmentID, rule.CategoryID,
			).Scan(&exists); err != nil {
				return fmt.Errorf("price_rule_repo: duplicate check: %w", err)
			}
			if exists {
				return domain.ErrPriceRuleExists
			}
		}
		err = tx.QueryRow(ctx, statement,
			rule.ID, rule.TenantID, rule.EquipmentID, rule.CategoryID, rule.BasePriceDay, rule.BasePriceWeek,
			rule.UseCompanyFactors, rule.Tiers, rule.QuantityTiers,
			rule.SeasonStart, rule.SeasonEnd, rule.SeasonAdjustBP, rule.IsActive,
		).Scan(&rule.CreatedAt, &rule.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPriceRuleNotFound
		}
		if err != nil {
			return fmt.Errorf("price_rule_repo: write: %w", err)
		}
		return nil
	})
}

// GetByID retrieves a price rule by ID within a tenant scope.
func (repo *PriceRuleRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.PriceRule, error) {
	return scanPriceRule(repo.pool.QueryRow(ctx, priceRuleSelect+` WHERE r.id = $1 AND r.tenant_id = $2`, id, tenantID))
}

// List returns a paginated list of price rules for a tenant.
func (repo *PriceRuleRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.PriceRuleFilter) ([]*domain.PriceRule, int64, error) {
	const where = ` WHERE r.tenant_id = $1 AND ($2::uuid IS NULL OR r.equipment_id = $2) AND ($3::uuid IS NULL OR r.category_id = $3)`
	var total int64
	if err := repo.pool.QueryRow(ctx, `SELECT COUNT(*) FROM price_rules r`+where, tenantID, filter.EquipmentID, filter.CategoryID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("price_rule_repo: list count: %w", err)
	}
	items, err := queryPriceRules(ctx, repo.pool,
		priceRuleSelect+where+` ORDER BY (r.equipment_id IS NOT NULL), LOWER(COALESCE(e.name, c.name, '')), r.created_at, r.id LIMIT $4 OFFSET $5`,
		tenantID, filter.EquipmentID, filter.CategoryID, filter.PerPage, int64(filter.Page-1)*int64(filter.PerPage))
	if err != nil {
		return nil, 0, fmt.Errorf("price_rule_repo: list: %w", err)
	}
	return items, total, nil
}

// Delete removes a price rule.
func (repo *PriceRuleRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	tag, err := repo.pool.Exec(ctx, `DELETE FROM price_rules WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if err != nil {
		return fmt.Errorf("price_rule_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrPriceRuleNotFound
	}
	return nil
}

// Factors returns the company-wide duration factors.
func (repo *PriceRuleRepo) Factors(ctx context.Context, tenantID uuid.UUID) ([]domain.DurationTier, error) {
	factors := []domain.DurationTier{}
	err := repo.pool.QueryRow(ctx, `SELECT duration_factors FROM price_settings WHERE tenant_id = $1`, tenantID).Scan(&factors)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("price_rule_repo: factors: %w", err)
	}
	return factors, nil
}

// SaveFactors replaces the company-wide duration factors.
func (repo *PriceRuleRepo) SaveFactors(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, factors []domain.DurationTier) error {
	if _, err := repo.pool.Exec(ctx, `
		INSERT INTO price_settings (tenant_id, duration_factors, updated_by) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id) DO UPDATE SET duration_factors = $2, updated_by = $3, updated_at = NOW()`,
		tenantID, factors, userID,
	); err != nil {
		return fmt.Errorf("price_rule_repo: save factors: %w", err)
	}
	return nil
}

// BillingDay returns how the company counts rental days.
func (repo *PriceRuleRepo) BillingDay(ctx context.Context, tenantID uuid.UUID) (string, error) {
	mode := rental.BillingCalendar
	err := repo.pool.QueryRow(ctx, `SELECT billing_day FROM price_settings WHERE tenant_id = $1`, tenantID).Scan(&mode)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("price_rule_repo: billing day: %w", err)
	}
	return mode, nil
}

// SaveBillingDay changes how rental days are counted from now on.
func (repo *PriceRuleRepo) SaveBillingDay(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, mode string) error {
	if _, err := repo.pool.Exec(ctx, `
		INSERT INTO price_settings (tenant_id, billing_day, updated_by) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id) DO UPDATE SET billing_day = $2, updated_by = $3, updated_at = NOW()`,
		tenantID, mode, userID,
	); err != nil {
		return fmt.Errorf("price_rule_repo: save billing day: %w", err)
	}
	return nil
}
