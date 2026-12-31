package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// SetAccess changes role and/or activation of a user in one transaction.
//
// All active administrators of the tenant are locked first, always in the same
// order. Two administrators demoting each other at the same time are therefore
// handled one after the other and the second one is refused.
func (r *UserRepo) SetAccess(ctx context.Context, tenantID, userID uuid.UUID, change domain.AccessChange) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("user_repo: set_access begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, role, COALESCE(is_active, true), anonymized_at IS NOT NULL FROM users
		WHERE tenant_id = $1 AND (id = $2 OR (role = 'admin' AND is_active))
		ORDER BY id FOR UPDATE`, tenantID, userID)
	if err != nil {
		return fmt.Errorf("user_repo: set_access lock: %w", err)
	}
	var role string
	var active, found, anonymized bool
	otherAdmins := 0
	for rows.Next() {
		var id uuid.UUID
		var rowRole string
		var rowActive, rowAnonymized bool
		if err := rows.Scan(&id, &rowRole, &rowActive, &rowAnonymized); err != nil {
			rows.Close()
			return fmt.Errorf("user_repo: set_access scan: %w", err)
		}
		if id == userID {
			role, active, anonymized, found = rowRole, rowActive, rowAnonymized, true
		} else if rowRole == domain.RoleAdmin && rowActive {
			otherAdmins++
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("user_repo: set_access rows: %w", err)
	}
	if !found {
		return domain.ErrUserNotFound
	}
	if anonymized {
		return domain.ErrUserAnonymized
	}

	newRole, newActive := role, active
	if change.Role != nil {
		newRole = *change.Role
	}
	if change.Active != nil {
		newActive = *change.Active
	}
	wasAdmin := role == domain.RoleAdmin && active
	staysAdmin := newRole == domain.RoleAdmin && newActive
	if wasAdmin && !staysAdmin && otherAdmins == 0 {
		return domain.ErrLastAdmin
	}

	if _, err := tx.Exec(ctx, `
		UPDATE users SET role = $3, is_active = $4, updated_at = NOW()
		WHERE tenant_id = $1 AND id = $2`, tenantID, userID, newRole, newActive); err != nil {
		return fmt.Errorf("user_repo: set_access update: %w", err)
	}
	// The role is part of the access token. Ending the sessions forces a new
	// login, so reduced rights apply once the short-lived access token expires.
	if !newActive || newRole != role {
		if _, err := tx.Exec(ctx, `UPDATE sessions SET is_active = false WHERE user_id = $1`, userID); err != nil {
			return fmt.Errorf("user_repo: set_access sessions: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("user_repo: set_access commit: %w", err)
	}
	return nil
}
