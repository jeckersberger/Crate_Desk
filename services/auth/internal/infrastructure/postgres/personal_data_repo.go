package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// PersonalDataRepo implements domain.UserPersonalDataRepository.
type PersonalDataRepo struct{ pool *pgxpool.Pool }

func NewPersonalDataRepo(pool *pgxpool.Pool) *PersonalDataRepo { return &PersonalDataRepo{pool: pool} }

func (r *PersonalDataRepo) Disclose(ctx context.Context, user *domain.User) (*domain.UserDisclosure, error) {
	result := &domain.UserDisclosure{User: user}
	rows, err := r.pool.Query(ctx, `SELECT id, user_id, COALESCE(ip_address,''), COALESCE(user_agent,''), last_activity, expires_at, COALESCE(is_active,false), created_at
		FROM sessions WHERE user_id=$1 ORDER BY created_at DESC LIMIT 5000`, user.ID)
	if err != nil {
		return nil, fmt.Errorf("personal_data_repo: sessions: %w", err)
	}
	result.Sessions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Session, error) {
		s := domain.Session{TenantID: user.TenantID}
		return s, row.Scan(&s.ID, &s.UserID, &s.IPAddress, &s.UserAgent, &s.LastActivity, &s.ExpiresAt, &s.IsActive, &s.CreatedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("personal_data_repo: sessions: %w", err)
	}
	rows, err = r.pool.Query(ctx, `SELECT email, role, created_at FROM invitations WHERE tenant_id=$1 AND lower(email)=lower($2) ORDER BY created_at DESC LIMIT 1000`, user.TenantID, user.Email)
	if err != nil {
		return nil, fmt.Errorf("personal_data_repo: invitations: %w", err)
	}
	if result.Invitations, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.DisclosedInvitation]); err != nil {
		return nil, fmt.Errorf("personal_data_repo: invitations: %w", err)
	}
	err = r.pool.QueryRow(ctx, `SELECT enabled_at FROM user_two_factor WHERE user_id=$1 AND tenant_id=$2`, user.ID, user.TenantID).Scan(&result.TwoFactor)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("personal_data_repo: two_factor: %w", err)
	}
	return result, nil
}

func (r *PersonalDataRepo) Anonymize(ctx context.Context, tenantID, userID uuid.UUID, passwordHash string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var email string
		var active bool
		var done *time.Time
		err := tx.QueryRow(ctx, `SELECT email, COALESCE(is_active,true), anonymized_at FROM users WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, userID).Scan(&email, &active, &done)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return domain.ErrUserNotFound
		case err != nil:
			return fmt.Errorf("personal_data_repo: lock: %w", err)
		case done != nil:
			return domain.ErrUserAnonymized
		case active:
			return domain.ErrUserActive
		}
		if _, err := tx.Exec(ctx, `DELETE FROM invitations WHERE tenant_id=$1 AND lower(email)=lower($2)`, tenantID, email); err != nil {
			return fmt.Errorf("personal_data_repo: invitations: %w", err)
		}
		// Wiederherstellungscodes und Aufträge für Passwort-Mails hängen an diesen Zeilen.
		for _, table := range []string{"sessions", "qr_login_tokens", "password_resets", "password_recovery_jobs", "password_reset_tokens", "two_factor_challenges", "user_two_factor"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE user_id=$1`, userID); err != nil {
				return fmt.Errorf("personal_data_repo: %s: %w", table, err)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET email='geloescht-' || id || '@anonymisiert.invalid', username=NULL, first_name='Ehemalige', last_name='Person',
				phone=NULL, avatar_url=NULL, password_hash=$3, role='viewer', failed_logins=0, locked_until=NULL, last_login=NULL,
				must_change_password=false, language='', anonymized_at=NOW()
			WHERE tenant_id=$1 AND id=$2`, tenantID, userID, passwordHash); err != nil {
			return fmt.Errorf("personal_data_repo: user: %w", err)
		}
		return nil
	})
}
