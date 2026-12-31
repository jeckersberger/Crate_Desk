package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ShiftReservations takes over the times and revisions the rental core has
// confirmed. A newer local state is left alone.
func (r *ProjectRepo) ShiftReservations(ctx context.Context, project, tenant uuid.UUID, moved []rental.Requirement) error {
	bound, ok := ctx.Value(projectTxKey{}).(projectTx)
	if !ok || bound.repo != r || bound.projectID != project || bound.tenantID != tenant {
		return apperrors.New("PROJECT_LOCK_REQUIRED", "Projekt konnte nicht geprüft werden. Bitte erneut versuchen.", 503)
	}
	for _, item := range moved {
		if item.Kind != rental.RequirementReservation {
			continue
		}
		if _, err := bound.tx.Exec(ctx, `UPDATE reservations SET start_date=$4,end_date=$5,starts_at=$6,ends_at=$7,rental_revision=$8
			WHERE id=$1 AND project_id=$2 AND tenant_id=$3 AND rental_requirement_id IS NOT NULL AND rental_revision<=$8`,
			item.ID, project, tenant, rental.Day(item.StartsAt), rental.LastDay(item.EndsAt), item.StartsAt, item.EndsAt, item.Revision); err != nil {
			return fmt.Errorf("project_repo: shift reservations: %w", err)
		}
	}
	return nil
}

func nilIfZeroTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

var _ domain.ReservationShifter = (*ProjectRepo)(nil)
