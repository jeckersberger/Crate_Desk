package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

const uniqueViolation = "23505"

// SetAccount ändert die Verknüpfung und schreibt den Protokolleintrag in einer Transaktion.
// Ein unveränderter Wert erzeugt keinen Eintrag.
func (r *CrewMemberRepo) SetAccount(ctx context.Context, tenantID, memberID uuid.UUID, userID *uuid.UUID, actor domain.Actor) (*domain.CrewMember, error) {
	var member *domain.CrewMember
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		member, err = scanCrewMember(tx.QueryRow(ctx,
			fmt.Sprintf(`SELECT %s FROM crew_members WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, crewMemberColumns), memberID, tenantID))
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrAccountMemberNotFound
		}
		if err != nil {
			return err
		}
		previous := member.UserID
		if sameAccount(previous, userID) {
			return nil
		}
		if err := tx.QueryRow(ctx,
			`UPDATE crew_members SET user_id = $3, updated_at = NOW() WHERE id = $1 AND tenant_id = $2 RETURNING updated_at`,
			memberID, tenantID, userID).Scan(&member.UpdatedAt); err != nil {
			return err
		}
		member.UserID = userID
		_, err = tx.Exec(ctx, `
			INSERT INTO crew_member_account_events (tenant_id, crew_member_id, old_user_id, new_user_id, actor_id, actor_email)
			VALUES ($1, $2, $3, $4, $5, $6)`, tenantID, memberID, previous, userID, actor.ID, actor.Email)
		return err
	})
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return member, nil
	case errors.Is(err, domain.ErrAccountMemberNotFound):
		return nil, err
	case errors.As(err, &pgErr) && pgErr.Code == uniqueViolation:
		return nil, domain.ErrAccountTaken
	}
	return nil, fmt.Errorf("crew_member_repo: set_account: %w", err)
}

func sameAccount(a, b *uuid.UUID) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// ListAccountEvents liefert das Protokoll der Verknüpfung, neueste Änderung zuerst.
func (r *CrewMemberRepo) ListAccountEvents(ctx context.Context, tenantID, memberID uuid.UUID) ([]*domain.AccountEvent, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, crew_member_id, old_user_id, new_user_id, actor_id, actor_email, created_at
		FROM crew_member_account_events WHERE tenant_id = $1 AND crew_member_id = $2 ORDER BY id DESC LIMIT 100`, tenantID, memberID)
	if err != nil {
		return nil, fmt.Errorf("crew_member_repo: list_account_events: %w", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.AccountEvent, error) {
		event := &domain.AccountEvent{}
		return event, row.Scan(&event.ID, &event.CrewMemberID, &event.OldUserID, &event.NewUserID, &event.ActorID, &event.ActorEmail, &event.CreatedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("crew_member_repo: list_account_events: %w", err)
	}
	return events, nil
}

var _ domain.AccountRepository = (*CrewMemberRepo)(nil)
