package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

const echeckColumns = `
	id, tenant_id, equipment_id, check_date, next_check_date, result, test_standard,
	performed_by, measuring_device, visual_inspection_ok, functional_test_ok,
	protection_conductor_resistance, insulation_resistance, leakage_current,
	protection_conductor_limit, limit_reason, notes, hold_active, hold_quantity, created_by, created_at`

// latestEChecks liefert je Gerät die letzte vollständige Prüfung. Unvollständige
// Protokolle heben eine nicht bestandene Prüfung nicht auf.
const latestEChecks = `
	SELECT DISTINCT ON (equipment_id) * FROM echeck_records
	WHERE tenant_id = $1 AND result <> 'pending'
	ORDER BY equipment_id, check_date DESC, created_at DESC`

// ECheckRepo implements domain.ECheckRepository using PostgreSQL.
type ECheckRepo struct {
	pool *pgxpool.Pool
}

// NewECheckRepo creates a new ECheckRepo.
func NewECheckRepo(pool *pgxpool.Pool) *ECheckRepo {
	return &ECheckRepo{pool: pool}
}

func scanECheck(row pgx.Row) (*domain.ECheckRecord, error) {
	r := &domain.ECheckRecord{}
	var checkDate time.Time
	var nextCheckDate *time.Time
	var standard, performedBy, device, limitReason, notes *string
	if err := row.Scan(
		&r.ID, &r.TenantID, &r.EquipmentID, &checkDate, &nextCheckDate, &r.Result, &standard,
		&performedBy, &device, &r.VisualInspectionOK, &r.FunctionalTestOK,
		&r.ProtectionConductorResistance, &r.InsulationResistance, &r.LeakageCurrent,
		&r.ProtectionConductorLimit, &limitReason, &notes, &r.HoldActive, &r.HoldQuantity, &r.CreatedBy, &r.CreatedAt,
	); err != nil {
		return nil, err
	}
	r.CheckDate = dateText(&checkDate)
	r.NextCheckDate = nilIfEmpty(dateText(nextCheckDate))
	r.TestStandard, r.PerformedBy, r.MeasuringDevice = text(standard), text(performedBy), text(device)
	r.LimitReason, r.Notes = text(limitReason), text(notes)
	return r, nil
}

// Create inserts a new E-Check record.
func (repo *ECheckRepo) Create(ctx context.Context, record *domain.ECheckRecord) error {
	err := repo.pool.QueryRow(ctx, `
		INSERT INTO echeck_records (
			id, tenant_id, equipment_id, check_date, next_check_date, result, test_standard,
			performed_by, measuring_device, visual_inspection_ok, functional_test_ok,
			protection_conductor_resistance, insulation_resistance, leakage_current,
			protection_conductor_limit, limit_reason, notes, created_by, hold_active, hold_quantity
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
		RETURNING created_at`,
		record.ID, record.TenantID, record.EquipmentID, record.CheckDate, record.NextCheckDate,
		record.Result, nilIfEmpty(record.TestStandard), nilIfEmpty(record.PerformedBy),
		nilIfEmpty(record.MeasuringDevice), record.VisualInspectionOK, record.FunctionalTestOK,
		record.ProtectionConductorResistance, record.InsulationResistance, record.LeakageCurrent,
		record.ProtectionConductorLimit, nilIfEmpty(record.LimitReason), nilIfEmpty(record.Notes), record.CreatedBy,
		record.HoldActive, record.HoldQuantity,
	).Scan(&record.CreatedAt)
	if violates(err, "echeck_records_pkey") {
		return domain.ErrAlreadySaved
	}
	if err != nil {
		return fmt.Errorf("echeck_repo: create: %w", err)
	}
	return nil
}

func (repo *ECheckRepo) Find(ctx context.Context, id, tenantID uuid.UUID) (*domain.ECheckRecord, error) {
	items, err := repo.query(ctx, `SELECT `+echeckColumns+` FROM echeck_records WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return items[0], nil
}

// List returns a filtered, paginated list of E-Check records for a tenant.
func (repo *ECheckRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.ECheckFilter) ([]*domain.ECheckRecord, int64, error) {
	where := conditions{}
	where.add("tenant_id = $%d", tenantID)
	if filter.EquipmentID != nil {
		where.add("equipment_id = $%d", *filter.EquipmentID)
	}
	clause := strings.Join(where.clauses, " AND ")

	var total int64
	if err := repo.pool.QueryRow(ctx, `SELECT COUNT(*) FROM echeck_records WHERE `+clause, where.args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("echeck_repo: list count: %w", err)
	}
	limit, offset := pageBounds(filter.Page, filter.PerPage)
	items, err := repo.query(ctx, fmt.Sprintf(
		`SELECT %s FROM echeck_records WHERE %s ORDER BY check_date DESC, created_at DESC, id LIMIT %s OFFSET %s`,
		echeckColumns, clause, where.next(limit), where.next(offset)), where.args...)
	return items, total, err
}

// ListOverdue liefert je Gerät die letzte Prüfung, deren Folgetermin vor today liegt.
func (repo *ECheckRepo) ListOverdue(ctx context.Context, tenantID uuid.UUID, today string) ([]*domain.ECheckRecord, error) {
	return repo.query(ctx, fmt.Sprintf(
		`WITH latest AS (%s) SELECT %s FROM latest WHERE next_check_date < $2::date ORDER BY next_check_date, id`,
		latestEChecks, echeckColumns), tenantID, today)
}

// ListByEquipment returns all E-Check records for a specific equipment item.
func (repo *ECheckRepo) ListByEquipment(ctx context.Context, equipmentID uuid.UUID, tenantID uuid.UUID) ([]*domain.ECheckRecord, error) {
	return repo.query(ctx, fmt.Sprintf(
		`SELECT %s FROM echeck_records WHERE equipment_id = $1 AND tenant_id = $2 ORDER BY check_date DESC, created_at DESC, id`,
		echeckColumns), equipmentID, tenantID)
}

func (repo *ECheckRepo) query(ctx context.Context, query string, args ...any) ([]*domain.ECheckRecord, error) {
	rows, err := repo.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("echeck_repo: query: %w", err)
	}
	items, err := collect(rows, scanECheck)
	if err != nil {
		return nil, fmt.Errorf("echeck_repo: %w", err)
	}
	return items, nil
}

// Ensure interface compliance at compile time.
var _ domain.ECheckRepository = (*ECheckRepo)(nil)
