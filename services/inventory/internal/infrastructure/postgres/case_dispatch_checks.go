package postgres

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"time"
)

func dispatchCheck(ctx context.Context, tx pgx.Tx, tenant, actor, op uuid.UUID, d rental.CaseDispatch, c rental.CaseDispatchCommand, now time.Time) (*rental.CaseDispatchCheckReport, error) {
	r := &rental.CaseDispatchCheckReport{ID: uuid.NewSHA1(tenant, []byte("case-dispatch-check:"+op.String())), DispatchID: d.ID, DispatchRevision: d.Revision, ActorID: actor, AcceptedAt: now, Eligible: true, Decisions: []rental.CaseDispatchDecision{}, WarningIDs: []string{}, Measurements: c.Measurements, Observations: c.Observations}
	if len(c.Measurements) != len(d.Snapshot.Items) {
		return nil, badCommand("Bitte für jede Position des Cases eine Menge zählen.")
	}
	measurements := map[uuid.UUID]*int64{}
	for _, m := range c.Measurements {
		measurements[m.EquipmentID] = m.Quantity
	}
	bound := map[uuid.UUID]int64{}
	for _, l := range d.Lines {
		bound[l.EquipmentID] = l.Quantity
	}
	levels := map[uuid.UUID]string{}
	for _, i := range d.Policy.Items {
		levels[i.EquipmentID] = i.RequirementLevel
	}
	expected := map[uuid.UUID]bool{}
	for _, i := range d.Snapshot.Items {
		q, ok := measurements[i.EquipmentID]
		if !ok {
			return nil, badCommand("Die gezählten Positionen passen nicht zum Inhalt des Cases. Bitte neu laden.")
		}
		expected[i.EquipmentID] = true
		decision := rental.CaseDispatchDecision{EquipmentID: i.EquipmentID, RequirementLevel: levels[i.EquipmentID], ExpectedQuantity: i.Quantity, ActualQuantity: q, BoundQuantity: bound[i.EquipmentID], Severity: "none", Code: "ok:" + i.EquipmentID.String()}
		if q != nil && *q < i.Quantity {
			decision.MissingQuantity = i.Quantity - *q
		}
		switch {
		case q == nil:
			decision.Severity = "blocker"
			decision.Code = "uncounted:" + i.EquipmentID.String()
		case *q != decision.BoundQuantity:
			decision.Severity = "blocker"
			decision.Code = "binding:" + i.EquipmentID.String()
		case *q < i.Quantity:
			decision.Code = "missing:" + i.EquipmentID.String()
			decision.Severity = map[string]string{"mandatory": "blocker", "recommended": "warning", "optional": "info"}[decision.RequirementLevel]
		}
		if decision.Severity == "blocker" {
			r.Eligible = false
		}
		if decision.Severity == "warning" {
			r.WarningIDs = append(r.WarningIDs, decision.Code)
		}
		r.Decisions = append(r.Decisions, decision)
	}
	for index, o := range c.Observations {
		if err := verifyCaseObservation(ctx, tx, tenant, o); err != nil {
			return nil, err
		}
		if o.EquipmentID == nil || !expected[*o.EquipmentID] {
			id := uuid.Nil
			if o.EquipmentID != nil {
				id = *o.EquipmentID
			}
			r.Eligible = false
			r.Decisions = append(r.Decisions, rental.CaseDispatchDecision{EquipmentID: id, RequirementLevel: "mandatory", Severity: "blocker", Code: fmt.Sprintf("observation:%d", index)})
		}
	}
	r.ManifestJSON, r.SHA256 = dispatchProof(r)
	return r, nil
}
func dispatchCheckoutProof(d rental.CaseDispatch, c rental.CaseDispatchCommand) error {
	if d.Check == nil || !d.Check.Eligible || d.Check.DispatchRevision != d.Revision-1 || c.CheckID == nil || *c.CheckID != d.Check.ID || c.CheckSHA256 != d.Check.SHA256 {
		return conflict("Vor der Ausgabe muss der Inhalt des Cases erfolgreich geprüft sein. Bitte die Inhaltsprüfung erneut ausführen.")
	}
	if len(c.AcknowledgedWarningIDs) != len(d.Check.WarningIDs) {
		return conflict("Bitte alle angezeigten Warnungen zu fehlendem Inhalt bestätigen.")
	}
	seen := map[string]bool{}
	for _, v := range c.AcknowledgedWarningIDs {
		if seen[v] {
			return badCommand("Eine Warnung wurde doppelt bestätigt. Bitte neu laden.")
		}
		seen[v] = true
	}
	for _, v := range d.Check.WarningIDs {
		if !seen[v] {
			return conflict("Bitte alle angezeigten Warnungen zu fehlendem Inhalt bestätigen.")
		}
	}
	return nil
}
