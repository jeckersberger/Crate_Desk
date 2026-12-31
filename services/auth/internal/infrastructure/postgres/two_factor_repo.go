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

// TwoFactorRepo implements domain.TwoFactorRepository using PostgreSQL.
type TwoFactorRepo struct{ pool *pgxpool.Pool }

func NewTwoFactorRepo(pool *pgxpool.Pool) *TwoFactorRepo { return &TwoFactorRepo{pool: pool} }

func (r *TwoFactorRepo) State(ctx context.Context, tenantID, userID uuid.UUID) (domain.TwoFactorState, error) {
	var state domain.TwoFactorState
	err := r.pool.QueryRow(ctx, `
		SELECT f.enabled_at IS NOT NULL, f.enabled_at, t.require_two_factor,
			(SELECT COUNT(*) FROM two_factor_recovery_codes c WHERE c.user_id = u.id AND c.used_at IS NULL)
		FROM users u JOIN tenants t ON t.id = u.tenant_id
		LEFT JOIN user_two_factor f ON f.user_id = u.id AND f.tenant_id = u.tenant_id
		WHERE u.id = $1 AND u.tenant_id = $2`, userID, tenantID).
		Scan(&state.Enabled, &state.EnabledAt, &state.Mandatory, &state.RecoveryCodes)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, domain.ErrUserNotFound
	}
	return state, wrapTwoFactor("state", err)
}

func (r *TwoFactorRepo) SavePending(ctx context.Context, tenantID, userID uuid.UUID, secret []byte) (bool, error) {
	return r.changed(ctx, "save_pending", `
		INSERT INTO user_two_factor (user_id, tenant_id, secret)
		SELECT id, tenant_id, $3 FROM users WHERE id = $1 AND tenant_id = $2
		ON CONFLICT (user_id) DO UPDATE SET secret = EXCLUDED.secret, last_step = 0, attempts = 0, attempts_since = NULL, updated_at = NOW()
		WHERE user_two_factor.enabled_at IS NULL AND user_two_factor.tenant_id = $2`, userID, tenantID, secret)
}

func (r *TwoFactorRepo) Secret(ctx context.Context, tenantID, userID uuid.UUID, enabled bool) ([]byte, error) {
	var secret []byte
	err := r.pool.QueryRow(ctx, `SELECT secret FROM user_two_factor
		WHERE user_id = $1 AND tenant_id = $2 AND (enabled_at IS NOT NULL) = $3`, userID, tenantID, enabled).Scan(&secret)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return secret, wrapTwoFactor("secret", err)
}

func (r *TwoFactorRepo) Enable(ctx context.Context, tenantID, userID uuid.UUID, secret []byte, step int64, codes []string, keep uuid.UUID) (bool, error) {
	return r.change(ctx, "enable", userID, keep, func(tx pgx.Tx) (bool, error) {
		tag, err := tx.Exec(ctx, `UPDATE user_two_factor SET enabled_at = NOW(), last_step = $4, attempts = 0, updated_at = NOW()
			WHERE user_id = $1 AND tenant_id = $2 AND secret = $3 AND enabled_at IS NULL AND updated_at > NOW() - interval '1 hour'`,
			userID, tenantID, secret, step)
		if err != nil || tag.RowsAffected() != 1 {
			return false, err
		}
		if err := replaceCodes(ctx, tx, userID, codes); err != nil {
			return false, err
		}
		_, err = tx.Exec(ctx, `UPDATE sessions SET second_factor = true WHERE id = $1 AND user_id = $2`, keep, userID)
		return true, err
	})
}

func (r *TwoFactorRepo) Remove(ctx context.Context, tenantID, userID, keep uuid.UUID) (bool, error) {
	return r.change(ctx, "remove", userID, keep, func(tx pgx.Tx) (bool, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM user_two_factor WHERE user_id = $1 AND tenant_id = $2 AND enabled_at IS NOT NULL`, userID, tenantID)
		return err == nil && tag.RowsAffected() == 1, err
	})
}

func (r *TwoFactorRepo) ReplaceCodes(ctx context.Context, tenantID, userID uuid.UUID, codes []string, keep uuid.UUID) error {
	done, err := r.change(ctx, "replace_codes", userID, keep, func(tx pgx.Tx) (bool, error) {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `SELECT user_id FROM user_two_factor
			WHERE user_id = $1 AND tenant_id = $2 AND enabled_at IS NOT NULL FOR UPDATE`, userID, tenantID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return true, replaceCodes(ctx, tx, userID, codes)
	})
	if err == nil && !done {
		return domain.ErrTwoFactorInactive
	}
	return err
}

// change beendet mit jeder Änderung am zweiten Schritt alle anderen Zugänge der Person:
// Sitzungen, offene QR-Codes und halbfertige Anmeldungen.
func (r *TwoFactorRepo) change(ctx context.Context, name string, userID, keep uuid.UUID, apply func(pgx.Tx) (bool, error)) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, wrapTwoFactor(name, err)
	}
	defer rollbackRecovery(tx)
	done, err := apply(tx)
	if err != nil || !done {
		return false, wrapTwoFactor(name, err)
	}
	for _, query := range []string{
		`UPDATE sessions SET is_active = false WHERE user_id = $1 AND id <> $2 AND is_active`,
		`UPDATE qr_login_tokens SET used = true WHERE user_id = $1 AND id <> $2 AND used = false`,
		`DELETE FROM two_factor_challenges WHERE user_id = $1 AND id <> $2`,
	} {
		if _, err := tx.Exec(ctx, query, userID, keep); err != nil {
			return false, wrapTwoFactor(name, err)
		}
	}
	return true, wrapTwoFactor(name, tx.Commit(ctx))
}

func replaceCodes(ctx context.Context, tx pgx.Tx, userID uuid.UUID, codes []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM two_factor_recovery_codes WHERE user_id = $1`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO two_factor_recovery_codes (user_id, code_hash) SELECT $1, unnest($2::text[])`, userID, codes)
	return err
}

func (r *TwoFactorRepo) ReserveAttempt(ctx context.Context, userID uuid.UUID, limit int, window time.Duration) (bool, error) {
	return r.changed(ctx, "reserve_attempt", `
		UPDATE user_two_factor SET
			attempts = CASE WHEN attempts_since > NOW() - $3 * interval '1 second' THEN attempts + 1 ELSE 1 END,
			attempts_since = CASE WHEN attempts_since > NOW() - $3 * interval '1 second' THEN attempts_since ELSE NOW() END
		WHERE user_id = $1 AND NOT (attempts >= $2 AND attempts_since > NOW() - $3 * interval '1 second')`, userID, limit, window.Seconds())
}

func (r *TwoFactorRepo) ResetAttempts(ctx context.Context, userID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE user_two_factor SET attempts = 0, attempts_since = NULL WHERE user_id = $1`, userID)
	return wrapTwoFactor("reset_attempts", err)
}

func (r *TwoFactorRepo) ConsumeStep(ctx context.Context, tenantID, userID uuid.UUID, step int64) (bool, error) {
	return r.changed(ctx, "consume_step", `UPDATE user_two_factor SET last_step = $3
		WHERE user_id = $1 AND tenant_id = $2 AND enabled_at IS NOT NULL AND last_step < $3`, userID, tenantID, step)
}

func (r *TwoFactorRepo) ConsumeRecoveryCode(ctx context.Context, tenantID, userID uuid.UUID, codeHash string) (bool, error) {
	return r.changed(ctx, "consume_recovery_code", `UPDATE two_factor_recovery_codes c SET used_at = NOW()
		FROM user_two_factor f WHERE f.user_id = c.user_id AND f.tenant_id = $2 AND f.enabled_at IS NOT NULL
		AND c.user_id = $1 AND c.code_hash = $3 AND c.used_at IS NULL`, userID, tenantID, codeHash)
}

func (r *TwoFactorRepo) CreateChallenge(ctx context.Context, c *domain.TwoFactorChallenge, open int) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return wrapTwoFactor("create_challenge", err)
	}
	defer rollbackRecovery(tx)
	// Die Sperre auf dem Konto hält die Obergrenze auch bei gleichzeitigen Anmeldungen ein.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, c.UserID); err != nil {
		return wrapTwoFactor("create_challenge", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM two_factor_challenges WHERE user_id = $1 AND (expires_at < NOW() OR id NOT IN (
		SELECT id FROM two_factor_challenges WHERE user_id = $1 AND expires_at >= NOW() ORDER BY created_at DESC LIMIT $2))`, c.UserID, open-1); err != nil {
		return wrapTwoFactor("create_challenge", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO two_factor_challenges (id, tenant_id, user_id, token_hash, purpose, credential_ref, max_attempts, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, clock_timestamp())`,
		c.ID, c.TenantID, c.UserID, c.TokenHash, c.Purpose, c.CredentialRef, c.MaxAttempts, c.ExpiresAt); err != nil {
		return wrapTwoFactor("create_challenge", err)
	}
	return wrapTwoFactor("create_challenge", tx.Commit(ctx))
}

const challengeColumns = `id, tenant_id, user_id, token_hash, purpose, credential_ref, max_attempts, expires_at`

func (r *TwoFactorRepo) GetChallenge(ctx context.Context, tokenHash string) (*domain.TwoFactorChallenge, error) {
	return r.challenge(ctx, `SELECT `+challengeColumns+` FROM two_factor_challenges
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > NOW() AND attempts < max_attempts`, tokenHash)
}

func (r *TwoFactorRepo) ClaimChallenge(ctx context.Context, tokenHash string) (*domain.TwoFactorChallenge, error) {
	return r.challenge(ctx, `UPDATE two_factor_challenges SET attempts = attempts + 1
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > NOW() AND attempts < max_attempts RETURNING `+challengeColumns, tokenHash)
}

func (r *TwoFactorRepo) challenge(ctx context.Context, query, tokenHash string) (*domain.TwoFactorChallenge, error) {
	c := &domain.TwoFactorChallenge{}
	err := r.pool.QueryRow(ctx, query, tokenHash).Scan(&c.ID, &c.TenantID, &c.UserID, &c.TokenHash, &c.Purpose, &c.CredentialRef, &c.MaxAttempts, &c.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrTwoFactorExpired
	}
	if err != nil {
		return nil, wrapTwoFactor("challenge", err)
	}
	return c, nil
}

func (r *TwoFactorRepo) FinishChallenge(ctx context.Context, id uuid.UUID) (bool, error) {
	return r.changed(ctx, "finish_challenge", `UPDATE two_factor_challenges SET used_at = NOW()
		WHERE id = $1 AND used_at IS NULL AND expires_at > NOW()`, id)
}

func (r *TwoFactorRepo) Mandatory(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	var mandatory bool
	err := r.pool.QueryRow(ctx, `SELECT require_two_factor FROM tenants WHERE id = $1`, tenantID).Scan(&mandatory)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrTenantNotFound
	}
	return mandatory, wrapTwoFactor("mandatory", err)
}

func (r *TwoFactorRepo) SetMandatory(ctx context.Context, tenantID uuid.UUID, mandatory bool) error {
	found, err := r.changed(ctx, "set_mandatory", `UPDATE tenants SET require_two_factor = $2 WHERE id = $1`, tenantID, mandatory)
	if err == nil && !found {
		return domain.ErrTenantNotFound
	}
	return err
}

func (r *TwoFactorRepo) EnabledUsers(ctx context.Context, tenantID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx, `SELECT user_id FROM user_two_factor WHERE tenant_id = $1 AND enabled_at IS NOT NULL ORDER BY user_id`, tenantID)
	if err != nil {
		return nil, wrapTwoFactor("enabled_users", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return ids, wrapTwoFactor("enabled_users", err)
}

func (r *TwoFactorRepo) changed(ctx context.Context, name, query string, args ...any) (bool, error) {
	tag, err := r.pool.Exec(ctx, query, args...)
	if err != nil {
		return false, wrapTwoFactor(name, err)
	}
	return tag.RowsAffected() == 1, nil
}

func wrapTwoFactor(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("two_factor_repo: %s: %w", name, err)
}

var _ domain.TwoFactorRepository = (*TwoFactorRepo)(nil)
