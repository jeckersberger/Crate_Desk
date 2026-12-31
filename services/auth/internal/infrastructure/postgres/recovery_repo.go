package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type RecoveryRepo struct{ pool *pgxpool.Pool }

func rollbackRecovery(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func NewRecoveryRepo(pool *pgxpool.Pool) *RecoveryRepo { return &RecoveryRepo{pool: pool} }

func (r *RecoveryRepo) Enqueue(ctx context.Context, token *domain.PasswordResetToken, job *domain.RecoveryJob, cooldown time.Duration) (bool, error) {
	if token == nil || job == nil || token.ID == uuid.Nil || token.UserID == uuid.Nil || token.TenantID == uuid.Nil ||
		job.TokenID != token.ID || job.UserID != token.UserID || job.TenantID != token.TenantID || len(job.Ciphertext) == 0 {
		return false, errors.New("invalid recovery job scope")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer rollbackRecovery(tx)
	var userID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT u.id FROM users u JOIN tenants t ON t.id=u.tenant_id
		WHERE u.id=$1 AND u.tenant_id=$2 AND u.is_active AND t.is_active FOR UPDATE OF u`, token.UserID, token.TenantID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var recent bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM password_reset_tokens
		WHERE user_id=$1 AND tenant_id=$2 AND created_at > clock_timestamp()-($3 * interval '1 second'))`,
		token.UserID, token.TenantID, cooldown.Seconds()).Scan(&recent)
	if err != nil {
		return false, err
	}
	if recent {
		return false, nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO password_reset_tokens(id,tenant_id,user_id,token_hash,expires_at,used)
		VALUES($1,$2,$3,$4,$5,false)`, token.ID, token.TenantID, token.UserID, token.TokenHash, token.ExpiresAt)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO password_recovery_jobs(id,tenant_id,user_id,token_id,ciphertext,expires_at)
		VALUES($1,$2,$3,$4,$5,$6)`, job.ID, job.TenantID, job.UserID, job.TokenID, job.Ciphertext, job.ExpiresAt)
	if err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// Complete locks the account before the token so two different reset links for
// the same account cannot race. All credential changes commit or roll back together.
func (r *RecoveryRepo) Complete(ctx context.Context, tokenHash, passwordHash string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollbackRecovery(tx)
	var userID, tenantID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT u.id,u.tenant_id FROM users u JOIN tenants t ON t.id=u.tenant_id
		JOIN password_reset_tokens p ON p.user_id=u.id AND p.tenant_id=u.tenant_id
		WHERE p.token_hash=$1 AND u.is_active AND t.is_active FOR UPDATE OF u`, tokenHash).Scan(&userID, &tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrResetTokenInvalid
	}
	if err != nil {
		return err
	}
	var tokenID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM password_reset_tokens WHERE token_hash=$1
		AND user_id=$2 AND tenant_id=$3 AND used=false AND expires_at>clock_timestamp() FOR UPDATE`,
		tokenHash, userID, tenantID).Scan(&tokenID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrResetTokenInvalid
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE users SET password_hash=$3,must_change_password=false,failed_logins=0,locked_until=NULL,updated_at=NOW()
		WHERE id=$1 AND tenant_id=$2`, userID, tenantID, passwordHash)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE password_reset_tokens SET used=true WHERE user_id=$1 AND tenant_id=$2`, userID, tenantID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE sessions SET is_active=false WHERE user_id=$1`, userID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE password_recovery_jobs SET status='cancelled',ciphertext=''::bytea,lease_id=NULL,lease_until=NULL
		WHERE user_id=$1 AND tenant_id=$2 AND status='pending'`, userID, tenantID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *RecoveryRepo) ClaimDelivery(ctx context.Context, lease time.Duration) (*domain.RecoveryJob, error) {
	// Expired/cancelled jobs retain harmless delivery metadata only.
	_, err := r.pool.Exec(ctx, `UPDATE password_recovery_jobs j SET status='expired',ciphertext=''::bytea,lease_id=NULL,lease_until=NULL
		WHERE status='pending' AND (expires_at<=clock_timestamp() OR NOT EXISTS(
		SELECT 1 FROM password_reset_tokens p JOIN users u ON u.id=p.user_id AND u.tenant_id=p.tenant_id
		JOIN tenants t ON t.id=u.tenant_id WHERE p.id=j.token_id AND p.used=false AND p.expires_at>clock_timestamp() AND u.is_active AND t.is_active))`)
	if err != nil {
		return nil, err
	}
	job := &domain.RecoveryJob{}
	err = r.pool.QueryRow(ctx, `WITH candidate AS (
		SELECT id FROM password_recovery_jobs WHERE status='pending' AND expires_at>clock_timestamp()
		AND next_attempt_at<=clock_timestamp() AND (lease_until IS NULL OR lease_until<=clock_timestamp())
		ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
		UPDATE password_recovery_jobs j SET lease_id=$1,lease_until=clock_timestamp()+($2 * interval '1 second'),attempts=attempts+1
		FROM candidate c WHERE j.id=c.id
		RETURNING j.id,j.tenant_id,j.user_id,j.token_id,j.ciphertext,j.expires_at,j.attempts,j.lease_id`,
		uuid.New(), lease.Seconds()).Scan(&job.ID, &job.TenantID, &job.UserID, &job.TokenID, &job.Ciphertext, &job.ExpiresAt, &job.Attempts, &job.LeaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return job, err
}

func (r *RecoveryRepo) FinishDelivery(ctx context.Context, job *domain.RecoveryJob, delivered bool, next time.Time, code string) error {
	// Only the current lease owner can acknowledge or reschedule this job.
	_, err := r.pool.Exec(ctx, `UPDATE password_recovery_jobs SET
		status=CASE WHEN $3 THEN 'delivered' WHEN expires_at<=clock_timestamp() THEN 'expired' ELSE 'pending' END,
		ciphertext=CASE WHEN $3 OR expires_at<=clock_timestamp() THEN ''::bytea ELSE ciphertext END,
		lease_id=NULL,lease_until=NULL,next_attempt_at=$4,last_code=$5
		WHERE id=$1 AND lease_id=$2 AND status='pending'`, job.ID, job.LeaseID, delivered, next, code)
	return err
}
