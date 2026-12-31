package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// SetupRepo implements domain.SetupRepository using PostgreSQL.
type SetupRepo struct {
	pool *pgxpool.Pool
}

// NewSetupRepo creates a new SetupRepo.
func NewSetupRepo(pool *pgxpool.Pool) *SetupRepo {
	return &SetupRepo{pool: pool}
}

// GetState retrieves the current setup state. Returns (nil, nil) if no setup
// row exists yet (i.e., setup has not been started). As soon as any account
// exists the setup counts as complete, even without a finished setup row
// (imported or seeded data). Otherwise a stranger could create an administrator.
func (r *SetupRepo) GetState(ctx context.Context) (*domain.SetupState, error) {
	query := `
		SELECT id, setup_token_hash, is_complete, completed_at, created_at
		FROM setup_state
		LIMIT 1`

	s := &domain.SetupState{}
	err := r.pool.QueryRow(ctx, query).Scan(
		&s.ID, &s.TokenHash, &s.IsComplete, &s.CompletedAt, &s.CreatedAt,
	)
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return nil, fmt.Errorf("setup_repo: get_state: %w", err)
	}
	if !s.IsComplete {
		if s.IsComplete, err = accountsExist(ctx, r.pool); err != nil {
			return nil, err
		}
	}
	if missing && !s.IsComplete {
		return nil, nil
	}
	return s, nil
}

func accountsExist(ctx context.Context, db rowQuerier) (exists bool, err error) {
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return false, fmt.Errorf("setup_repo: accounts exist: %w", err)
	}
	return exists, nil
}

// ReplaceState opens the setup with a new token; an unfinished one becomes invalid.
func (r *SetupRepo) ReplaceState(ctx context.Context, state *domain.SetupState) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM setup_state WHERE is_complete IS NOT TRUE`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO setup_state (id, setup_token_hash, is_complete) VALUES ($1, $2, false)
			RETURNING created_at`, state.ID, state.TokenHash).Scan(&state.CreatedAt)
	})
	if err != nil {
		return fmt.Errorf("setup_repo: replace_state: %w", err)
	}
	return nil
}

// rowQuerier is satisfied by the pool and by a transaction.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Complete stores tenant and administrator and closes the setup. Either all of
// it is stored or nothing, so a failed attempt can simply be repeated.
func (r *SetupRepo) Complete(ctx context.Context, state *domain.SetupState, tenant *domain.Tenant, admin *domain.User) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("setup_repo: complete begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`UPDATE setup_state SET is_complete = true, completed_at = NOW() WHERE id = $1 AND is_complete = false`, state.ID)
	if err != nil {
		return fmt.Errorf("setup_repo: complete state: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrSetupComplete
	}
	// The lock lets a second setup see the account of the first one.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('auth:setup', 0))`); err != nil {
		return fmt.Errorf("setup_repo: complete lock: %w", err)
	}
	if exists, err := accountsExist(ctx, tx); err != nil {
		return err
	} else if exists {
		return domain.ErrSetupComplete
	}
	if err := insertTenant(ctx, tx, tenant); err != nil {
		return err
	}
	if err := insertUser(ctx, tx, admin); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("setup_repo: complete commit: %w", err)
	}
	return nil
}
