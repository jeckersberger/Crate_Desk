package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type smtpConnectionKey struct{}

func (r *SMTPRepo) testQueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if c, ok := ctx.Value(smtpConnectionKey{}).(*pgxpool.Conn); ok {
		return c.QueryRow(ctx, sql, args...)
	}
	return r.pool.QueryRow(ctx, sql, args...)
}
func (r *SMTPRepo) testBegin(ctx context.Context) (pgx.Tx, error) {
	if c, ok := ctx.Value(smtpConnectionKey{}).(*pgxpool.Conn); ok {
		return c.Begin(ctx)
	}
	return r.pool.Begin(ctx)
}

// Hold a session lock across transport execution, while the durable claim is
// committed separately. Concurrent retries see the final receipt; after a crash
// PostgreSQL releases the lock and the existing claim remains unknown, never resent.
func (r *SMTPRepo) LockTest(ctx context.Context, tenant, op uuid.UUID) (context.Context, func(), error) {
	key := tenant.String() + ":smtp-send:" + op.String()
	for {
		conn, err := r.pool.Acquire(ctx)
		if err != nil {
			return ctx, nil, err
		}
		var locked bool
		err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, key).Scan(&locked)
		if err != nil {
			conn.Release()
			return ctx, nil, err
		}
		if locked {
			return context.WithValue(ctx, smtpConnectionKey{}, conn), func() {
				release, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				var unlocked bool
				err := conn.QueryRow(release, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, key).Scan(&unlocked)
				if err != nil || !unlocked {
					_ = conn.Conn().Close(release)
				}
				conn.Release()
			}, nil
		}
		conn.Release()
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx, nil, ctx.Err()
		case <-timer.C:
		}
	}
}
