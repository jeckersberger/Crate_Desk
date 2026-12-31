package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"time"
)

func dispatchProof(v any) (string, string) {
	raw, _ := json.Marshal(v)
	m := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &m)
	delete(m, "sha256")
	delete(m, "manifest_json")
	return caseManifest(m)
}
func dispatchOperation(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID, hash string) (*rental.CaseDispatchReceipt, *rental.CaseDispatchResolution, error) {
	if err := warehouseLock(ctx, tx, tenant, op); err != nil {
		return nil, nil, err
	}
	var saved string
	var raw, res []byte
	err := tx.QueryRow(ctx, `SELECT command_hash,result,resolution FROM case_dispatch_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&saved, &raw, &res)
	if err == nil {
		if saved != hash {
			return nil, nil, conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
		}
		var receipt *rental.CaseDispatchReceipt
		var resolution *rental.CaseDispatchResolution
		if len(raw) > 0 {
			receipt = &rental.CaseDispatchReceipt{}
			err = json.Unmarshal(raw, receipt)
		}
		if len(res) > 0 {
			resolution = &rental.CaseDispatchResolution{}
			err = json.Unmarshal(res, resolution)
			resolution.Command = canonicalDispatchCommand(resolution.Action, resolution.Command)
		}
		return receipt, resolution, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	var used bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM warehouse_operation_claims WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM stock_count_resolutions WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM flightcase_operations WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM flightcase_resolutions WHERE tenant_id=$1 AND operation_id=$2)`, tenant, op).Scan(&used)
	if used {
		return nil, nil, conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
	}
	return nil, nil, err
}
func dispatchPolicy(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, s rental.FlightcaseSnapshot) (rental.CasePolicy, error) {
	p := rental.CasePolicy{CaseID: s.Case.ID, TenantID: tenant, CaseType: "Standard", Items: []rental.CasePolicyItem{}}
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT result FROM case_policies WHERE tenant_id=$1 AND case_id=$2`, tenant, s.Case.ID).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	if err == nil {
		if err = json.Unmarshal(raw, &p); err != nil {
			return p, err
		}
	}
	levels := map[uuid.UUID]string{}
	for _, i := range p.Items {
		levels[i.EquipmentID] = i.RequirementLevel
	}
	p.Items = []rental.CasePolicyItem{}
	for _, i := range s.Items {
		level := levels[i.EquipmentID]
		if level == "" {
			level = "mandatory"
		}
		p.Items = append(p.Items, rental.CasePolicyItem{EquipmentID: i.EquipmentID, RequirementLevel: level})
	}
	return p, nil
}
func (r *RentalRepo) CasePolicy(ctx context.Context, tenant, id uuid.UUID) (p *rental.CasePolicy, err error) {
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		s, e := caseSnapshot(ctx, tx, tenant, id)
		if e != nil {
			return e
		}
		v, e := dispatchPolicy(ctx, tx, tenant, s)
		p = &v
		return e
	})
	return
}
func dispatchLoad(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (d rental.CaseDispatch, err error) {
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT result FROM case_dispatches WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, apperrors.ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal(raw, &d)
	}
	return
}
func dispatchSave(ctx context.Context, tx pgx.Tx, d rental.CaseDispatch) error {
	raw, _ := json.Marshal(d)
	_, err := tx.Exec(ctx, `INSERT INTO case_dispatches(tenant_id,id,case_id,project_id,status,revision,result) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(tenant_id,id) DO UPDATE SET status=EXCLUDED.status,revision=EXCLUDED.revision,result=EXCLUDED.result`, d.TenantID, d.ID, d.CaseID, d.ProjectID, d.Status, d.Revision, raw)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM case_dispatch_lines WHERE tenant_id=$1 AND dispatch_id=$2`, d.TenantID, d.ID); err != nil {
		return err
	}
	for _, l := range d.Lines {
		prepared := int64(0)
		if d.Status == "prepared" {
			prepared = l.Quantity
		}
		_, err = tx.Exec(ctx, `INSERT INTO case_dispatch_lines(tenant_id,dispatch_id,equipment_id,allocation_id,prepared,outstanding,from_location_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, d.TenantID, d.ID, l.EquipmentID, l.AllocationID, prepared, l.Outstanding, l.FromLocationID)
		if err != nil {
			return err
		}
	}
	return nil
}
func (r *RentalRepo) CaseDispatch(ctx context.Context, tenant, id uuid.UUID) (d *rental.CaseDispatch, err error) {
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error { v, e := dispatchLoad(ctx, tx, tenant, id); d = &v; return e })
	return
}
func (r *RentalRepo) CaseDispatchList(ctx context.Context, tenant uuid.UUID, project, caseID *uuid.UUID, page, size int) (items []rental.CaseDispatch, total int64, err error) {
	items = []rental.CaseDispatch{}
	if page < 1 || size < 1 || size > 100 {
		return items, 0, badCommand("Die Seitenangabe ist ungültig. Bitte neu laden.")
	}
	err = r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM case_dispatches WHERE tenant_id=$1 AND ($2::uuid IS NULL OR project_id=$2) AND ($3::uuid IS NULL OR case_id=$3)`, tenant, project, caseID).Scan(&total)
	if err != nil {
		return
	}
	rows, e := r.pool.Query(ctx, `SELECT result FROM case_dispatches WHERE tenant_id=$1 AND ($2::uuid IS NULL OR project_id=$2) AND ($3::uuid IS NULL OR case_id=$3) ORDER BY (status IN ('draft','prepared','checked_out')) DESC,(result->>'updated_at')::timestamptz DESC,id LIMIT $4 OFFSET $5`, tenant, project, caseID, size, (page-1)*size)
	if e != nil {
		err = e
		return
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var d rental.CaseDispatch
		if err = rows.Scan(&raw); err != nil {
			return
		}
		if err = json.Unmarshal(raw, &d); err != nil {
			return
		}
		items = append(items, d)
	}
	err = rows.Err()
	return
}
func (r *RentalRepo) CaseDispatchHistory(ctx context.Context, tenant, id uuid.UUID, page, size int) (items []rental.CaseDispatchReceipt, total int64, err error) {
	items = []rental.CaseDispatchReceipt{}
	if _, err = r.CaseDispatch(ctx, tenant, id); err != nil {
		return
	}
	if page < 1 || size < 1 || size > 100 {
		return items, 0, badCommand("Die Seitenangabe ist ungültig. Bitte neu laden.")
	}
	err = r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM case_dispatch_operations WHERE tenant_id=$1 AND result->'dispatch'->>'id'=$2`, tenant, id.String()).Scan(&total)
	if err != nil {
		return
	}
	rows, e := r.pool.Query(ctx, `SELECT result FROM case_dispatch_operations WHERE tenant_id=$1 AND result->'dispatch'->>'id'=$2 ORDER BY accepted_at,operation_id LIMIT $3 OFFSET $4`, tenant, id.String(), size, (page-1)*size)
	if e != nil {
		err = e
		return
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var receipt rental.CaseDispatchReceipt
		if err = rows.Scan(&raw); err != nil {
			return
		}
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return
		}
		items = append(items, receipt)
	}
	err = rows.Err()
	return
}
func (r *RentalRepo) ResolveCaseDispatch(ctx context.Context, tenant, actor, op uuid.UUID, c rental.CaseDispatchResolve) (result *rental.CaseDispatchResolution, err error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	parsed, e := ValidateCaseDispatch(c.Action, c.Command)
	if e != nil {
		return nil, e
	}
	if op != parsed || c.Action == "create" && c.TargetID != nil || c.Action != "create" && (c.TargetID == nil || *c.TargetID == uuid.Nil) {
		return nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	c.Command = canonicalDispatchCommand(c.Action, c.Command)
	target := uuid.Nil
	if c.TargetID != nil {
		target = *c.TargetID
	}
	hash := countHash(actor, target, "case-dispatch."+c.Action, c.Command)
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		receipt, res, e := dispatchOperation(ctx, tx, tenant, op, hash)
		if e != nil {
			return e
		}
		if res != nil {
			result = res
			return nil
		}
		result = &rental.CaseDispatchResolution{OperationID: op, TenantID: tenant, ActorID: actor, TargetID: c.TargetID, Action: c.Action, Outcome: "cancelled", ResolvedAt: time.Now().UTC(), Command: c.Command, Receipt: receipt}
		if receipt != nil {
			result.Outcome = "accepted"
			result.ResolvedAt = receipt.AcceptedAt
			return nil
		}
		raw, _ := json.Marshal(result)
		_, e = tx.Exec(ctx, `INSERT INTO case_dispatch_operations(tenant_id,operation_id,target_id,command_hash,resolution) VALUES($1,$2,$3,$4,$5)`, tenant, op, c.TargetID, hash, raw)
		return e
	})
	return
}
