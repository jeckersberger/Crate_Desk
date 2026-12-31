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

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// SessionRepo implements domain.SessionRepository using PostgreSQL.
type SessionRepo struct {
	pool *pgxpool.Pool
}

// NewSessionRepo creates a new SessionRepo.
func NewSessionRepo(pool *pgxpool.Pool) *SessionRepo {
	return &SessionRepo{pool: pool}
}

// Create inserts a new session and scans back the generated fields.
func (r *SessionRepo) Create(ctx context.Context, session *domain.Session) error {
	query := `
		INSERT INTO sessions (
			id, user_id, token_hash, ip_address, user_agent,
			last_activity, expires_at, is_active, second_factor
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at`

	err := r.pool.QueryRow(ctx, query,
		session.ID, session.UserID, session.TokenHash, session.IPAddress, session.UserAgent,
		session.LastActivity, session.ExpiresAt, session.IsActive, session.SecondFactor,
	).Scan(&session.ID, &session.CreatedAt)
	if err != nil {
		return fmt.Errorf("session_repo: create: %w", err)
	}
	return nil
}

// GetByTokenHash retrieves an active, non-expired session by its token hash.
func (r *SessionRepo) GetByTokenHash(ctx context.Context, tokenHash string) (*domain.Session, error) {
	query := `
		SELECT id, user_id, token_hash, ip_address, user_agent,
			last_activity, expires_at, is_active, created_at, second_factor
		FROM sessions
		WHERE token_hash = $1 AND is_active = true AND expires_at > NOW()`

	s := &domain.Session{}
	err := r.pool.QueryRow(ctx, query, tokenHash).Scan(
		&s.ID, &s.UserID, &s.TokenHash, &s.IPAddress, &s.UserAgent,
		&s.LastActivity, &s.ExpiresAt, &s.IsActive, &s.CreatedAt, &s.SecondFactor,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("session_repo: get_by_token_hash: %w", err)
	}
	return s, nil
}

// Deactivate marks a single session as inactive.
func (r *SessionRepo) Deactivate(ctx context.Context, sessionID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE sessions SET is_active = false WHERE id = $1`,
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("session_repo: deactivate: %w", err)
	}
	return nil
}

// DeactivateAllForUser marks all sessions for a user as inactive.
func (r *SessionRepo) DeactivateAllForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE sessions SET is_active = false WHERE user_id = $1`,
		userID,
	)
	if err != nil {
		return fmt.Errorf("session_repo: deactivate_all_for_user: %w", err)
	}
	return nil
}

// UpdateLastActivity refreshes the last_activity timestamp for a session.
func (r *SessionRepo) UpdateLastActivity(ctx context.Context, sessionID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE sessions SET last_activity = NOW() WHERE id = $1`,
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("session_repo: update_last_activity: %w", err)
	}
	return nil
}

// RotateTokenHash implements the single-use exchange of a refresh token.
func (r *SessionRepo) RotateTokenHash(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE sessions SET token_hash = $3, last_activity = NOW()
		 WHERE id = $1 AND token_hash = $2 AND is_active = true AND expires_at > NOW()`,
		sessionID, oldHash, newHash,
	)
	if err != nil {
		return false, fmt.Errorf("session_repo: rotate_token_hash: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// ListActiveForUser returns the user's usable sessions, most recent first.
func (r *SessionRepo) ListActiveForUser(ctx context.Context, userID uuid.UUID) ([]*domain.Session, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, COALESCE(ip_address, ''), COALESCE(user_agent, ''),
			last_activity, expires_at, is_active, created_at, second_factor
		FROM sessions
		WHERE user_id = $1 AND is_active = true AND expires_at > NOW()
		ORDER BY last_activity DESC, created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("session_repo: list_active: %w", err)
	}
	defer rows.Close()
	sessions := make([]*domain.Session, 0)
	for rows.Next() {
		s := &domain.Session{}
		if err := rows.Scan(&s.ID, &s.UserID, &s.IPAddress, &s.UserAgent,
			&s.LastActivity, &s.ExpiresAt, &s.IsActive, &s.CreatedAt, &s.SecondFactor); err != nil {
			return nil, fmt.Errorf("session_repo: list_active scan: %w", err)
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

// DeactivateForUser ends one session if it belongs to the user.
func (r *SessionRepo) DeactivateForUser(ctx context.Context, userID, sessionID uuid.UUID) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE sessions SET is_active = false WHERE id = $1 AND user_id = $2 AND is_active = true`,
		sessionID, userID,
	)
	if err != nil {
		return false, fmt.Errorf("session_repo: deactivate_for_user: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// DeactivateOthers ends all of the user's sessions except keep.
func (r *SessionRepo) DeactivateOthers(ctx context.Context, userID, keep uuid.UUID) (int64, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE sessions SET is_active = false WHERE user_id = $1 AND id <> $2 AND is_active = true`,
		userID, keep,
	)
	if err != nil {
		return 0, fmt.Errorf("session_repo: deactivate_others: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CleanupExpired removes expired or deactivated sessions and returns
// the number of rows deleted.
func (r *SessionRepo) CleanupExpired(ctx context.Context) (int64, error) {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM sessions WHERE expires_at < NOW() OR is_active = false`,
	)
	if err != nil {
		return 0, fmt.Errorf("session_repo: cleanup_expired: %w", err)
	}
	return tag.RowsAffected(), nil
}

// KnownAddress reports whether the user signed in from this address since the given time.
func (r *SessionRepo) KnownAddress(ctx context.Context, userID uuid.UUID, address string, since time.Time) (bool, error) {
	var known bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sessions WHERE user_id = $1 AND ip_address = $2 AND created_at >= $3)`,
		userID, address, since,
	).Scan(&known)
	if err != nil {
		return false, fmt.Errorf("session_repo: known_address: %w", err)
	}
	return known, nil
}
