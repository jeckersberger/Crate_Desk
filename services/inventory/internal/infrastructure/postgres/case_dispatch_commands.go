package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"sort"
	"time"
)

func (r *RentalRepo) ExecuteCaseDispatch(ctx context.Context, tenant, actor uuid.UUID, target *uuid.UUID, action string, raw json.RawMessage, verify RentalVerifier) (result *rental.CaseDispatchReceipt, err error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	op, err := ValidateCaseDispatch(action, raw)
	if err != nil {
		return nil, err
	}
	id := uuid.Nil
	if target != nil {
		id = *target
	}
	if action == "create" && target != nil || action != "create" && id == uuid.Nil {
		return nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	raw = canonicalDispatchCommand(action, raw)
	hash := countHash(actor, id, "case-dispatch."+action, raw)
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		saved, res, e := dispatchOperation(ctx, tx, tenant, op, hash)
		if e != nil {
			return e
		}
		if res != nil {
			return conflict("Dieser Vorgang wurde abgebrochen. Bitte neu laden und erneut ausführen.")
		}
		if saved != nil {
			result = saved
			return nil
		}
		if action == "checkout" || action == "return" {
			var c rental.CaseDispatchCommand
			_ = json.Unmarshal(raw, &c)
			children := []uuid.UUID{}
			for _, v := range c.ExpectedStockRevisions {
				children = append(children, uuid.NewSHA1(op, []byte("case-movement:"+v.EquipmentID.String())))
			}
			sort.Slice(children, func(i, j int) bool { return children[i].String() < children[j].String() })
			for _, child := range children {
				if _, _, e = dispatchOperation(ctx, tx, tenant, child, "reserved-case-child"); e != nil {
					return e
				}
			}
		}
		if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "case-dispatch-scope:"+tenant.String()); e != nil {
			return e
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		result = &rental.CaseDispatchReceipt{OperationID: op, TenantID: tenant, ActorID: actor, Action: action, AcceptedAt: now, Movements: []rental.CaseDispatchMovement{}}
		if action == "policy" {
			var c rental.CasePolicyCommand
			_ = json.Unmarshal(raw, &c)
			s, e := caseSnapshot(ctx, tx, tenant, id)
			if e != nil {
				return e
			}
			if !s.Case.IsActive || s.Case.Revision != c.ExpectedCaseRevision {
				return conflict("Das Case wurde zwischenzeitlich geändert oder archiviert. Bitte neu laden.")
			}
			p, e := dispatchPolicy(ctx, tx, tenant, s)
			if e != nil {
				return e
			}
			if p.Revision != c.ExpectedRevision {
				return conflict("Die Ausgaberegeln wurden zwischenzeitlich geändert. Bitte neu laden.")
			}
			if len(c.Items) != len(s.Items) {
				return badCommand("Bitte für jede Position des Cases eine Ausgaberegel festlegen.")
			}
			expected := map[uuid.UUID]bool{}
			for _, i := range s.Items {
				expected[i.EquipmentID] = true
			}
			for _, i := range c.Items {
				if !expected[i.EquipmentID] {
					return badCommand("Eine Ausgaberegel gehört zu einem Gerät, das nicht im Case ist. Bitte neu laden.")
				}
			}
			var active bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM case_dispatches WHERE tenant_id=$1 AND case_id=$2 AND status IN ('prepared','checked_out'))`, tenant, id).Scan(&active); e != nil {
				return e
			}
			if active {
				return conflict("Das Case ist vorbereitet oder ausgegeben. Bitte erst die Vorbereitung abbrechen oder das Case zurücknehmen.")
			}
			p.Revision++
			p.CaseType = c.CaseType
			p.Items = c.Items
			sort.Slice(p.Items, func(i, j int) bool { return p.Items[i].EquipmentID.String() < p.Items[j].EquipmentID.String() })
			data, _ := json.Marshal(p)
			_, e = tx.Exec(ctx, `INSERT INTO case_policies(tenant_id,case_id,revision,result) VALUES($1,$2,$3,$4) ON CONFLICT(tenant_id,case_id) DO UPDATE SET revision=EXCLUDED.revision,result=EXCLUDED.result`, tenant, id, p.Revision, data)
			if e != nil {
				return e
			}
			result.Policy = &p
		} else {
			var d rental.CaseDispatch
			if action == "create" {
				var c rental.CaseDispatchCreate
				_ = json.Unmarshal(raw, &c)
				state, e := lockProjectGate(ctx, tx, tenant, c.ProjectID)
				if e != nil {
					return e
				}
				if state != "open" {
					return conflict("Das Projekt ist abgeschlossen. Bitte zuerst das Projekt wieder öffnen.")
				}
				if verify == nil {
					return conflict("Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.")
				}
				if e = verify(ctx, "project", c.ProjectID); e != nil {
					return e
				}
				s, e := caseSnapshot(ctx, tx, tenant, c.CaseID)
				if e != nil {
					return e
				}
				p, e := dispatchPolicy(ctx, tx, tenant, s)
				if e != nil {
					return e
				}
				if !s.Case.IsActive || s.Case.Revision != c.ExpectedCaseRevision || p.Revision != c.ExpectedPolicyRevision {
					return conflict("Das Case oder seine Ausgaberegeln wurden zwischenzeitlich geändert. Bitte neu laden.")
				}
				var exists bool
				if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM case_dispatches WHERE tenant_id=$1 AND case_id=$2 AND status IN ('draft','prepared','checked_out'))`, tenant, c.CaseID).Scan(&exists); e != nil {
					return e
				}
				if exists {
					return conflict("Für dieses Case läuft bereits eine Ausgabe. Bitte diese zuerst abschließen oder abbrechen.")
				}
				d = rental.CaseDispatch{ID: uuid.NewSHA1(tenant, []byte("case-dispatch:"+op.String())), TenantID: tenant, CaseID: c.CaseID, ProjectID: c.ProjectID, ActorID: actor, Revision: 1, Status: "draft", CreatedAt: now, UpdatedAt: now, Notes: c.Notes, Snapshot: s, Policy: p, Lines: []rental.CaseDispatchLine{}}
				for _, l := range c.Lines {
					d.Lines = append(d.Lines, rental.CaseDispatchLine{CaseDispatchPlanLine: l})
				}
				if e = dispatchValidatePlan(ctx, tx, d, false, verify); e != nil {
					return e
				}
			} else {
				var c rental.CaseDispatchCommand
				_ = json.Unmarshal(raw, &c)
				// Read immutable scope before locks; all mutations then serialize project -> case -> dispatch -> equipment.
				var project, caseID uuid.UUID
				if e = tx.QueryRow(ctx, `SELECT project_id,case_id FROM case_dispatches WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&project, &caseID); e != nil {
					if e == pgx.ErrNoRows {
						return apperrors.ErrNotFound
					}
					return e
				}
				state, e := lockProjectGate(ctx, tx, tenant, project)
				if e != nil {
					return e
				}
				if action != "return" && action != "cancel" && state != "open" {
					return conflict("Das Projekt ist abgeschlossen. Bitte zuerst das Projekt wieder öffnen.")
				}
				s, e := caseSnapshot(ctx, tx, tenant, caseID)
				if e != nil {
					return e
				}
				d, e = dispatchLoad(ctx, tx, tenant, id)
				if e != nil {
					return e
				}
				if d.Revision != c.ExpectedRevision {
					return conflict("Die Case-Ausgabe wurde zwischenzeitlich geändert. Bitte neu laden.")
				}
				d.Revision++
				d.UpdatedAt = now
				switch action {
				case "replace":
					if d.Status != "draft" {
						return conflict("Nur ein Entwurf der Case-Ausgabe kann geändert werden.")
					}
					d.Lines = []rental.CaseDispatchLine{}
					for _, l := range c.Lines {
						d.Lines = append(d.Lines, rental.CaseDispatchLine{CaseDispatchPlanLine: l})
					}
					d.Notes = c.Notes
					d.Snapshot = s
					d.Policy, e = dispatchPolicy(ctx, tx, tenant, s)
					if e == nil {
						e = dispatchValidatePlan(ctx, tx, d, false, verify)
					}
				case "prepare":
					if d.Status != "draft" {
						return conflict("Nur ein Entwurf der Case-Ausgabe kann vorbereitet werden.")
					}
					if !s.Case.IsActive || len(s.Items) == 0 {
						return conflict("Das Case ist archiviert oder leer. Bitte ein aktives Case mit Inhalt wählen.")
					}
					if verify == nil {
						return conflict("Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.")
					}
					if e = verify(ctx, "project", d.ProjectID); e != nil {
						return e
					}
					d.Snapshot = s
					d.Policy, e = dispatchPolicy(ctx, tx, tenant, s)
					if e == nil {
						e = dispatchValidatePlan(ctx, tx, d, true, verify)
					}
					d.Status = "prepared"
					d.Check = nil
				case "check", "checkout":
					if d.Status != "prepared" {
						return conflict("Das Case ist noch nicht vorbereitet. Bitte zuerst vorbereiten.")
					}
					p, pe := dispatchPolicy(ctx, tx, tenant, s)
					if pe != nil {
						return pe
					}
					if !s.Case.IsActive || s.SHA256 != d.Snapshot.SHA256 || p.Revision != d.Policy.Revision {
						return conflict("Das Case oder seine Ausgaberegeln wurden geändert. Bitte die Ausgabe abbrechen und neu vorbereiten.")
					}
					if action == "check" {
						d.Check, e = dispatchCheck(ctx, tx, tenant, actor, op, d, c, now)
					} else {
						e = dispatchCheckoutProof(d, c)
						if e == nil {
							result.Movements, e = dispatchMove(ctx, tx, tenant, actor, op, &d, c, now, verify)
						}
						d.Status = "checked_out"
					}
				case "return":
					if d.Status != "checked_out" {
						return conflict("Das Case ist nicht ausgegeben und kann nicht zurückgenommen werden.")
					}
					result.Movements, e = dispatchMove(ctx, tx, tenant, actor, op, &d, c, now, verify)
					if *c.ContainerReturned {
						d.ContainerReturned = true
					}
					out := int64(0)
					for _, l := range d.Lines {
						out += l.Outstanding
					}
					if out == 0 && d.ContainerReturned {
						d.Status = "returned"
					}
				case "cancel":
					if d.Status != "draft" && d.Status != "prepared" {
						return conflict("Das Case ist bereits ausgegeben. Abbrechen ist nur vor der Ausgabe möglich.")
					}
					d.Status = "cancelled"
				}
				if e != nil {
					return e
				}
			}
			if e = dispatchSave(ctx, tx, d); e != nil {
				return e
			}
			result.Dispatch = &d
		}
		result.ManifestJSON, result.SHA256 = dispatchProof(result)
		data, _ := json.Marshal(result)
		if _, e = tx.Exec(ctx, `INSERT INTO case_dispatch_operations(tenant_id,operation_id,target_id,command_hash,result,accepted_at) VALUES($1,$2,$3,$4,$5,$6)`, tenant, op, target, hash, data, now); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,$4,$5)`, uuid.New(), tenant, op, "case_dispatch."+action, data)
		return e
	})
	return
}

func dispatchValidatePlan(ctx context.Context, tx pgx.Tx, d rental.CaseDispatch, prepare bool, verify RentalVerifier) error {
	expected := map[uuid.UUID]bool{}
	for _, i := range d.Snapshot.Items {
		expected[i.EquipmentID] = true
	}
	lines := append([]rental.CaseDispatchLine{}, d.Lines...)
	sort.Slice(lines, func(i, j int) bool { return lines[i].EquipmentID.String() < lines[j].EquipmentID.String() })
	for _, l := range lines {
		if !expected[l.EquipmentID] {
			return badCommand("Ein Gerät gehört nicht zum Inhalt dieses Cases. Bitte neu laden.")
		}
		var exists bool
		var kind string
		if e := tx.QueryRow(ctx, `SELECT is_active,kind FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, d.TenantID, l.EquipmentID).Scan(&exists, &kind); e != nil {
			return e
		}
		if kind == domain.KindConsumable {
			return conflict("Verbrauchsmaterial kommt nicht mit dem Case zurück. Bitte diese Position weglassen und einzeln für das Projekt ausgeben.")
		}
		a, e := scanAllocation(tx.QueryRow(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND id=$2`, d.TenantID, l.AllocationID))
		if e != nil {
			return conflict("Die Reservierung wurde nicht gefunden. Bitte neu laden.")
		}
		if a.EquipmentID != l.EquipmentID || a.ProjectID != d.ProjectID || a.Status == "released" {
			return conflict("Die Reservierung wurde freigegeben oder gehört zu einem anderen Projekt oder Gerät. Bitte neu laden.")
		}
		if !prepare {
			continue
		}
		p, e := packedTotal(ctx, tx, d.TenantID, l.AllocationID)
		if e != nil {
			return e
		}
		if p != nil {
			return conflict("Das Gerät steht bereits auf einer Packliste. Bitte dort zuerst entfernen.")
		}
		reserved, _, e := caseAllocationClaims(ctx, tx, d.TenantID, l.AllocationID)
		if e != nil {
			return e
		}
		if int64(a.Quantity-a.CheckedOut)-reserved < l.Quantity {
			return conflict("Für dieses Projekt ist nicht genug reserviert. Bitte die Reservierung erhöhen.")
		}
		s, e := stockLocked(ctx, tx, d.TenantID, l.EquipmentID, time.Now().UTC())
		if e != nil {
			return e
		}
		if !s.IsActive || s.ReconciliationRequired || s.Condition == "damaged" || s.Condition == "decommissioned" || s.Status == "retired" || s.Status == "in_maintenance" || s.QuantityAvailable-s.PreparedRemaining < l.Quantity {
			return conflict("Es ist nicht genug einsatzbereiter Bestand frei.")
		}
		if s.QuantityAvailable-s.PreparedRemaining-s.QuantityHeld < l.Quantity {
			return heldConflict(s)
		}
		if e = verifyLocation(ctx, verify, l.FromLocationID, true); e != nil {
			return e
		}
		reservedSource, e := caseSourcePrepared(ctx, tx, d.TenantID, l.EquipmentID, l.FromLocationID)
		if e != nil {
			return e
		}
		if dispatchLocationBalance(s, l.FromLocationID)-reservedSource < l.Quantity {
			return conflict("Am gewählten Lagerplatz ist nicht genug verfügbar.")
		}
	}
	return nil
}
