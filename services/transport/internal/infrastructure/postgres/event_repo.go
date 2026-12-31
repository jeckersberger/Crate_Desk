package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// EventRepo implements domain.OrderEventRepository using PostgreSQL.
type EventRepo struct {
	pool *pgxpool.Pool
}

// NewEventRepo creates a new EventRepo.
func NewEventRepo(pool *pgxpool.Pool) *EventRepo {
	return &EventRepo{pool: pool}
}

func scanEvent(row pgx.Row) (*domain.OrderEvent, error) {
	e := &domain.OrderEvent{}
	err := row.Scan(&e.ID, &e.TenantID, &e.OrderID, &e.Kind, &e.FromStatus, &e.ToStatus,
		&e.Note, &e.ActorID, &e.ActorEmail, &e.CreatedAt)
	if err != nil {
		return nil, err
	}
	return e, nil
}

// Create appends an entry to the tour log.
func (r *EventRepo) Create(ctx context.Context, e *domain.OrderEvent) error {
	_, err := conn(ctx, r.pool).Exec(ctx, `
		INSERT INTO transport_order_events (id, tenant_id, order_id, kind, from_status, to_status, note, actor_id, actor_email)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.ID, e.TenantID, e.OrderID, e.Kind, nilIfEmpty(e.FromStatus), nilIfEmpty(e.ToStatus),
		nilIfEmpty(e.Note), e.ActorID, e.ActorEmail)
	if err != nil {
		return fmt.Errorf("event_repo: create: %w", err)
	}
	return nil
}

// ListByOrder returns the tour log in chronological order.
func (r *EventRepo) ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.OrderEvent, error) {
	rows, err := conn(ctx, r.pool).Query(ctx, `
		SELECT id, tenant_id, order_id, kind, COALESCE(from_status, ''), COALESCE(to_status, ''),
			COALESCE(note, ''), actor_id, actor_email, created_at
		FROM transport_order_events WHERE order_id = $1 AND tenant_id = $2 ORDER BY created_at, id`, orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("event_repo: list_by_order: %w", err)
	}
	items, err := collect(rows, scanEvent)
	if err != nil {
		return nil, fmt.Errorf("event_repo: list_by_order: %w", err)
	}
	return items, nil
}

// Ensure interface compliance at compile time.
var _ domain.OrderEventRepository = (*EventRepo)(nil)
