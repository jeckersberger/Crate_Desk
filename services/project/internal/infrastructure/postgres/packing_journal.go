package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func (r *PacklistRepo) FindPackingOperation(ctx context.Context, tenant, op uuid.UUID) (*domain.PackingOperation, error) {
	var raw []byte
	err := r.db(ctx).QueryRow(ctx, `SELECT operation FROM packlist_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result domain.PackingOperation
	err = json.Unmarshal(raw, &result)
	return &result, err
}
func (r *PacklistRepo) PreparePackingOperation(ctx context.Context, tenant uuid.UUID, op *domain.PackingOperation) (*domain.PackingOperation, error) {
	raw, err := json.Marshal(op)
	if err != nil {
		return nil, err
	}
	_, err = r.journalPool.Exec(ctx, `INSERT INTO packlist_operations(tenant_id,operation_id,project_id,request_hash,operation) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, tenant, op.OperationID, op.ProjectID, op.RequestHash, raw)
	if err != nil {
		return nil, err
	}
	stored, err := r.FindPackingOperation(ctx, tenant, op.OperationID)
	if err != nil {
		return nil, err
	}
	if stored.RequestHash != op.RequestHash {
		return nil, apperrors.Wrap(apperrors.ErrConflict, "Idempotency-Key wurde bereits für eine andere Packlistenänderung verwendet")
	}
	return stored, nil
}
func (r *PacklistRepo) packingTx(ctx context.Context, tenant, project uuid.UUID) (pgx.Tx, error) {
	bound, ok := ctx.Value(projectTxKey{}).(projectTx)
	if !ok || bound.repo.pool != r.pool || bound.tenantID != tenant || bound.projectID != project {
		return nil, apperrors.New("PROJECT_LOCK_REQUIRED", "Packliste erfordert eine gesperrte Projekttransaktion", 503)
	}
	return bound.tx, nil
}
func (r *PacklistRepo) SavePackingHeader(ctx context.Context, header *domain.Packlist, creating bool) error {
	tx, err := r.packingTx(ctx, header.TenantID, header.ProjectID)
	if err != nil {
		return err
	}
	if creating {
		_, err = tx.Exec(ctx, `INSERT INTO packlists(id,project_id,tenant_id,name,status,created_by,created_at,revision) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(id) DO NOTHING`, header.ID, header.ProjectID, header.TenantID, header.Name, header.Status, header.CreatedBy, header.CreatedAt, header.Revision)
		if err != nil {
			return err
		}
		existing, err := r.GetByID(ctx, header.ID, header.TenantID)
		if err != nil {
			return err
		}
		if existing.ProjectID != header.ProjectID || existing.Name != header.Name || existing.Status != header.Status || existing.Revision != header.Revision {
			return apperrors.Wrap(apperrors.ErrConflict, "Packlistenänderung wurde durch einen neueren Stand ersetzt")
		}
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE packlists SET status=$3,revision=$4 WHERE id=$1 AND tenant_id=$2 AND (revision=$4-1 OR (revision=$4 AND status=$3))`, header.ID, header.TenantID, header.Status, header.Revision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperrors.Wrap(apperrors.ErrConflict, "Packlistenänderung wurde durch einen neueren Stand ersetzt")
	}
	return nil
}
func (r *PacklistRepo) SavePackingItem(ctx context.Context, tenant, project uuid.UUID, item *domain.PacklistItem) error {
	tx, err := r.packingTx(ctx, tenant, project)
	if err != nil {
		return err
	}
	var parent uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM packlists WHERE id=$1 AND tenant_id=$2 AND project_id=$3`, item.PacklistID, tenant, project).Scan(&parent); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		return err
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO packlist_items(id,packlist_id,equipment_id,quantity_planned,quantity_packed,quantity_returned,status,damaged,allocation_id,packing_revision,rental_projection,notes)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
 ON CONFLICT(id) DO UPDATE SET equipment_id=EXCLUDED.equipment_id,quantity_planned=EXCLUDED.quantity_planned,quantity_packed=EXCLUDED.quantity_packed,quantity_returned=EXCLUDED.quantity_returned,status=EXCLUDED.status,damaged=EXCLUDED.damaged,allocation_id=EXCLUDED.allocation_id,packing_revision=EXCLUDED.packing_revision,rental_projection=EXCLUDED.rental_projection
 WHERE packlist_items.packlist_id=EXCLUDED.packlist_id AND packlist_items.packing_revision<=EXCLUDED.packing_revision`, item.ID, item.PacklistID, item.EquipmentID, item.QuantityPlanned, item.QuantityPacked, item.QuantityReturned, item.Status, item.Damaged, item.AllocationID, item.PackingRevision, raw, item.Notes)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperrors.ErrConflict
	}
	return nil
}
func (r *PacklistRepo) FinishPackingOperation(ctx context.Context, tenant, op uuid.UUID, result json.RawMessage) error {
	bound, ok := ctx.Value(projectTxKey{}).(projectTx)
	if !ok || bound.repo.pool != r.pool || bound.tenantID != tenant {
		return apperrors.ErrForbidden
	}
	_, err := bound.tx.Exec(ctx, `UPDATE packlist_operations SET result=$3 WHERE tenant_id=$1 AND operation_id=$2`, tenant, op, result)
	return err
}

var _ domain.PackingJournal = (*PacklistRepo)(nil)
