package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func (r *ReservationRepo) FindOperation(ctx context.Context, tenant, op uuid.UUID) (*domain.ReservationOperation, error) {
	var row domain.ReservationOperation
	var command, original []byte
	err := r.db(ctx).QueryRow(ctx, `SELECT request_hash,command,original_reservation FROM reservation_rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&row.RequestHash, &command, &original)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(command, &row.Command); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(original, &row.Original); err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *ReservationRepo) PrepareOperation(ctx context.Context, tenant uuid.UUID, op *domain.ReservationOperation) (*domain.ReservationOperation, error) {
	command, err := json.Marshal(op.Command)
	if err != nil {
		return nil, err
	}
	original, err := json.Marshal(op.Original)
	if err != nil {
		return nil, err
	}
	// Deliberately use the pool, not the surrounding project transaction. A lost
	// HTTP response or rollback must never discard the immutable command revision.
	_, err = r.journalPool.Exec(ctx, `INSERT INTO reservation_rental_operations(tenant_id,operation_id,request_hash,command,original_reservation) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, tenant, op.Command.OperationID, op.RequestHash, command, original)
	if err != nil {
		return nil, err
	}
	stored, err := r.FindOperation(ctx, tenant, op.Command.OperationID)
	if err != nil {
		return nil, err
	}
	if stored.RequestHash != op.RequestHash {
		return nil, apperrors.Wrap(apperrors.ErrConflict, "Idempotency-Key wurde bereits für eine andere Reservierungsänderung verwendet")
	}
	return stored, nil
}

func (r *ReservationRepo) SaveProjection(ctx context.Context, res *domain.Reservation, result *rental.RequirementResult) error {
	bound, ok := ctx.Value(projectTxKey{}).(projectTx)
	if !ok || bound.repo.pool != r.pool || bound.projectID != res.ProjectID || bound.tenantID != res.TenantID {
		return apperrors.New("PROJECT_LOCK_REQUIRED", "Reservierung erfordert eine gesperrte Projekttransaktion", 503)
	}
	tag, err := bound.tx.Exec(ctx, `INSERT INTO reservations(id,tenant_id,project_id,equipment_id,quantity,start_date,end_date,status,rental_requirement_id,rental_revision,allocation_id,created_at,starts_at,ends_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
 ON CONFLICT(id) DO UPDATE SET quantity=EXCLUDED.quantity,start_date=EXCLUDED.start_date,end_date=EXCLUDED.end_date,status=EXCLUDED.status,rental_requirement_id=EXCLUDED.rental_requirement_id,rental_revision=EXCLUDED.rental_revision,allocation_id=EXCLUDED.allocation_id,starts_at=EXCLUDED.starts_at,ends_at=EXCLUDED.ends_at
 WHERE reservations.tenant_id=EXCLUDED.tenant_id AND reservations.project_id=EXCLUDED.project_id AND reservations.equipment_id=EXCLUDED.equipment_id AND reservations.rental_revision<=EXCLUDED.rental_revision`, res.ID, res.TenantID, res.ProjectID, res.EquipmentID, res.Quantity, res.StartDate, res.EndDate, res.Status, res.RentalRequirementID, res.RentalRevision, res.AllocationID, res.CreatedAt, nilIfZeroTime(res.StartsAt), nilIfZeroTime(res.EndsAt))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperrors.Wrap(apperrors.ErrConflict, "Reservierungsänderung wurde durch einen neueren Stand ersetzt")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = bound.tx.Exec(ctx, `UPDATE reservation_rental_operations SET result=$3 WHERE tenant_id=$1 AND operation_id=$2`, res.TenantID, result.OperationID, encoded)
	return err
}

var _ domain.ReservationJournal = (*ReservationRepo)(nil)
