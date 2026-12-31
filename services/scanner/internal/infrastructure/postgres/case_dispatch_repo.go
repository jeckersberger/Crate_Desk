package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// RecordCaseDispatch commits the whole group, its inventory proof and all scan
// events together. Inventory acceptance precedes this transaction; an exact
// retry repairs a failed scanner write without booking stock again.
func (r *ScanEventRepo) RecordCaseDispatch(ctx context.Context, receipt *rental.CaseDispatchReceipt, input []*domain.ScanEvent) (events []*domain.ScanEvent, err error) {
	if receipt == nil || receipt.Dispatch == nil || receipt.OperationID == uuid.Nil || receipt.TenantID == uuid.Nil || receipt.ActorID == uuid.Nil || receipt.Dispatch.ID == uuid.Nil {
		return nil, apperrors.ErrBadRequest
	}
	for _, event := range input {
		if event == nil {
			return nil, apperrors.ErrBadRequest
		}
	}
	events = make([]*domain.ScanEvent, 0, len(input))
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "scanner-case:"+receipt.TenantID.String()+":"+receipt.OperationID.String()); e != nil {
			return e
		}
		var actor, dispatch uuid.UUID
		var hash string
		var raw []byte
		e := tx.QueryRow(ctx, `SELECT actor_id,dispatch_id,receipt_sha256,events FROM scan_case_receipts WHERE tenant_id=$1 AND operation_id=$2`, receipt.TenantID, receipt.OperationID).Scan(&actor, &dispatch, &hash, &raw)
		if e == nil {
			if actor != receipt.ActorID || dispatch != receipt.Dispatch.ID || hash != receipt.SHA256 {
				return apperrors.ErrConflict
			}
			return json.Unmarshal(raw, &events)
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		ordered := append([]*domain.ScanEvent{}, input...)
		sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID.String() < ordered[j].ID.String() })
		stored := map[uuid.UUID]*domain.ScanEvent{}
		for _, event := range ordered {
			if event == nil || event.ID == uuid.Nil || stored[event.ID] != nil || event.TenantID != receipt.TenantID || event.UserID != receipt.ActorID || event.CaseReference == nil || event.CaseReference.OperationID != receipt.OperationID || event.CaseReference.ReceiptSHA256 != receipt.SHA256 {
				return apperrors.ErrBadRequest
			}
			ref, e := json.Marshal(event.CaseReference)
			if e != nil {
				return e
			}
			value, e := scanScanEvent(tx.QueryRow(ctx, `INSERT INTO scan_events(id,tenant_id,user_id,equipment_id,project_id,allocation_id,action,quantity,disposition,location_id,from_location_id,to_location_id,source_unassigned,stock_revision,timestamp,synced_at,case_reference) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING `+scanEventColumns, event.ID, event.TenantID, event.UserID, event.EquipmentID, event.ProjectID, event.AllocationID, event.Action, event.Quantity, event.Disposition, event.LocationID, event.FromLocationID, event.ToLocationID, event.SourceUnassigned, event.StockRevision, event.Timestamp, event.SyncedAt, ref))
			if e != nil {
				return e
			}
			stored[value.ID] = value
		}
		for _, event := range input {
			events = append(events, stored[event.ID])
		}
		raw, e = json.Marshal(events)
		if e != nil {
			return e
		}
		proof, e := json.Marshal(receipt)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO scan_case_receipts(tenant_id,operation_id,actor_id,dispatch_id,receipt_sha256,receipt,events) VALUES($1,$2,$3,$4,$5,$6,$7)`, receipt.TenantID, receipt.OperationID, receipt.ActorID, receipt.Dispatch.ID, receipt.SHA256, proof, raw); e != nil {
			return e
		}
		for _, event := range events {
			if _, e = tx.Exec(ctx, `INSERT INTO scan_case_events(tenant_id,operation_id,event_id) VALUES($1,$2,$3)`, receipt.TenantID, receipt.OperationID, event.ID); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}

func completeCaseGroups(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, events []*domain.ScanEvent, ids []uuid.UUID) error {
	groups := []uuid.UUID{}
	for _, event := range events {
		if event.CaseReference != nil {
			groups = append(groups, event.CaseReference.OperationID)
		}
	}
	if len(groups) == 0 {
		return nil
	}
	var missing bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM scan_case_events WHERE tenant_id=$1 AND operation_id=ANY($2::uuid[]) AND NOT(event_id=ANY($3::uuid[])))`, tenant, groups, ids).Scan(&missing); err != nil {
		return err
	}
	if missing {
		return apperrors.Wrap(apperrors.ErrConflict, "Kofferbuchung muss vollständig in einer Übergabe bestätigt werden")
	}
	return nil
}

var _ domain.CaseEventRepository = (*ScanEventRepo)(nil)
