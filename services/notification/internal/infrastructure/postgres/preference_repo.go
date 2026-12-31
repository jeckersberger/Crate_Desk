package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

const preferenceColumns = `id, tenant_id, user_id, channel, type, enabled, recipient_email, created_at, updated_at`

type PreferenceRepo struct {
	pool *pgxpool.Pool
}

func NewPreferenceRepo(pool *pgxpool.Pool) *PreferenceRepo {
	return &PreferenceRepo{pool: pool}
}

func (r *PreferenceRepo) List(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) ([]*domain.NotificationPreference, error) {
	return r.query(ctx, `tenant_id = $1 AND user_id = $2 ORDER BY type, channel`, tenantID, userID)
}

func (r *PreferenceRepo) EnabledFor(ctx context.Context, tenantID uuid.UUID, prefType, channel string) ([]*domain.NotificationPreference, error) {
	return r.query(ctx, `tenant_id = $1 AND type = $2 AND channel = $3 AND enabled ORDER BY user_id`, tenantID, prefType, channel)
}

func (r *PreferenceRepo) CompanyOff(ctx context.Context, tenantID uuid.UUID) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT type FROM notification_company_settings WHERE tenant_id = $1 AND NOT enabled`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("preference_repo: company: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *PreferenceRepo) SetCompany(ctx context.Context, tenantID, actorID uuid.UUID, pref domain.CompanyPreference) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO notification_company_settings (tenant_id, type, enabled, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, type) DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		tenantID, pref.Type, pref.Enabled, actorID)
	if err != nil {
		return fmt.Errorf("preference_repo: set company: %w", err)
	}
	return nil
}

func (r *PreferenceRepo) Unsubscribed(ctx context.Context, tenantID uuid.UUID, prefType, channel string) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx, `SELECT user_id FROM notification_preferences WHERE tenant_id = $1 AND type = $2 AND channel = $3 AND NOT enabled`, tenantID, prefType, channel)
	if err != nil {
		return nil, fmt.Errorf("preference_repo: unsubscribed: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (r *PreferenceRepo) query(ctx context.Context, where string, args ...interface{}) ([]*domain.NotificationPreference, error) {
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`SELECT %s FROM notification_preferences WHERE %s`, preferenceColumns, where), args...)
	if err != nil {
		return nil, fmt.Errorf("preference_repo: list: %w", err)
	}
	defer rows.Close()

	var items []*domain.NotificationPreference
	for rows.Next() {
		p := &domain.NotificationPreference{}
		if err := rows.Scan(
			&p.ID, &p.TenantID, &p.UserID, &p.Channel, &p.Type,
			&p.Enabled, &p.RecipientEmail, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("preference_repo: list scan: %w", err)
		}
		items = append(items, p)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("preference_repo: list rows: %w", err)
	}
	return items, nil
}

func (r *PreferenceRepo) Upsert(ctx context.Context, pref *domain.NotificationPreference) error {
	query := `
		INSERT INTO notification_preferences (id, tenant_id, user_id, channel, type, enabled, recipient_email)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tenant_id, user_id, channel, type)
		DO UPDATE SET enabled = EXCLUDED.enabled, recipient_email = EXCLUDED.recipient_email, updated_at = NOW()
		RETURNING id, created_at, updated_at`

	err := r.pool.QueryRow(ctx, query,
		pref.ID, pref.TenantID, pref.UserID, pref.Channel, pref.Type, pref.Enabled, pref.RecipientEmail,
	).Scan(&pref.ID, &pref.CreatedAt, &pref.UpdatedAt)
	if err != nil {
		return fmt.Errorf("preference_repo: upsert: %w", err)
	}
	return nil
}
