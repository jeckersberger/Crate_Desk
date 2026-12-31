package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/domain"
)

const (
	auditLogColumns = `id, tenant_id, sequence_number, user_id, action, entity_type, entity_id,
	COALESCE(event_type, ''), event_payload, created_at, COALESCE(checksum, ''), COALESCE(prev_checksum, '')`
	hashVersion = 2
)

type AuditLogRepo struct {
	pool *pgxpool.Pool
}

func NewAuditLogRepo(pool *pgxpool.Pool) *AuditLogRepo {
	return &AuditLogRepo{pool: pool}
}

func scanAuditLog(row pgx.Row) (*domain.AuditLog, error) {
	entry := &domain.AuditLog{Details: map[string]string{}}
	var details []byte
	if err := row.Scan(&entry.ID, &entry.TenantID, &entry.SequenceNumber, &entry.UserID, &entry.Action, &entry.EntityType, &entry.EntityID,
		&entry.Step, &details, &entry.CreatedAt, &entry.Checksum, &entry.PrevChecksum); err != nil {
		return nil, err
	}
	if len(details) > 0 {
		if err := json.Unmarshal(details, &entry.Details); err != nil {
			return nil, fmt.Errorf("details of audit entry %s: %w", entry.ID, err)
		}
	}
	return entry, nil
}

// Append serializes the entries of a tenant, so that every checksum follows the previous one.
func (r *AuditLogRepo) Append(ctx context.Context, entry *domain.AuditLog) error {
	details := entry.Details
	if details == nil {
		details = map[string]string{}
	}
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("audit_log_repo: encode details: %w", err)
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('audit:' || $1::text, 0))`, entry.TenantID); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM audit_logs WHERE id = $1)`, entry.ID).Scan(&exists); err != nil {
			return err
		}
		if exists { // repeated delivery
			return nil
		}
		err := tx.QueryRow(ctx, `SELECT checksum FROM audit_logs WHERE tenant_id = $1 AND hash_version = $2 ORDER BY sequence_number DESC LIMIT 1`,
			entry.TenantID, hashVersion).Scan(&entry.PrevChecksum)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		entry.Checksum = entry.ComputeChecksum()
		return tx.QueryRow(ctx, `
			INSERT INTO audit_logs (id, tenant_id, user_id, action, entity_type, entity_id, event_type, event_payload, created_at, checksum, prev_checksum, hash_version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
			RETURNING sequence_number`,
			entry.ID, entry.TenantID, entry.UserID, entry.Action, entry.EntityType, entry.EntityID, entry.Step, payload,
			entry.CreatedAt, entry.Checksum, entry.PrevChecksum, hashVersion).Scan(&entry.SequenceNumber)
	})
	if err != nil {
		return fmt.Errorf("audit_log_repo: append: %w", err)
	}
	return nil
}

func (r *AuditLogRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.AuditLog, error) {
	entry, err := scanAuditLog(r.pool.QueryRow(ctx, `SELECT `+auditLogColumns+` FROM audit_logs WHERE id = $1 AND tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("audit_log_repo: get_by_id: %w", err)
	}
	return entry, nil
}

func conditions(tenantID uuid.UUID, filter domain.AuditLogFilter) (string, []any) {
	clauses, args := []string{"tenant_id = $1"}, []any{tenantID}
	add := func(clause string, value any) {
		args = append(args, value)
		clauses = append(clauses, fmt.Sprintf(clause, len(args)))
	}
	if filter.Action != "" {
		add("action = $%d", filter.Action)
	}
	if filter.EntityType != "" {
		add("entity_type = $%d", filter.EntityType)
	}
	if filter.EntityID != nil {
		add("entity_id = $%d", *filter.EntityID)
	}
	if filter.UserID != nil {
		add("user_id = $%d", *filter.UserID)
	}
	for clause, limit := range map[string]time.Time{"created_at >= $%d": filter.From, "created_at < $%d": filter.To} {
		if !limit.IsZero() {
			add(clause, limit)
		}
	}
	return strings.Join(clauses, " AND "), args
}

func (r *AuditLogRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.AuditLogFilter) ([]*domain.AuditLog, int64, error) {
	where, args := conditions(tenantID, filter)
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_logs WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("audit_log_repo: count: %w", err)
	}
	page, perPage := max(filter.Page, 1), filter.PerPage
	if perPage < 1 {
		perPage = 20
	}
	query := fmt.Sprintf(`SELECT %s FROM audit_logs WHERE %s ORDER BY sequence_number DESC LIMIT $%d OFFSET $%d`, auditLogColumns, where, len(args)+1, len(args)+2)
	items := []*domain.AuditLog{}
	err := r.visit(ctx, query, append(args, perPage, (page-1)*perPage), func(entry *domain.AuditLog) error {
		items = append(items, entry)
		return nil
	})
	return items, total, err
}

func (r *AuditLogRepo) Each(ctx context.Context, tenantID uuid.UUID, filter domain.AuditLogFilter, chainOnly bool, visit func(*domain.AuditLog) error) error {
	where, args := conditions(tenantID, filter)
	if chainOnly {
		where += fmt.Sprintf(" AND hash_version = %d", hashVersion)
	}
	return r.visit(ctx, `SELECT `+auditLogColumns+` FROM audit_logs WHERE `+where+` ORDER BY sequence_number`, args, visit)
}

func (r *AuditLogRepo) visit(ctx context.Context, query string, args []any, visit func(*domain.AuditLog) error) error {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("audit_log_repo: query: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		entry, err := scanAuditLog(rows)
		if err != nil {
			return fmt.Errorf("audit_log_repo: scan: %w", err)
		}
		if err := visit(entry); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("audit_log_repo: rows: %w", err)
	}
	return nil
}
