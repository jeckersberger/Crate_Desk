package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"sort"
	"strings"
	"time"
)

func caseWriteError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23514") {
		return conflict("Der Barcode ist bereits vergeben, oder Inhalt oder Mengen passen nicht. Bitte die Angaben prüfen.")
	}
	return err
}
func ValidateFlightcaseCheck(c rental.FlightcaseCheck) error {
	if c.OperationID == uuid.Nil || c.ExpectedRevision < 1 || len(c.SnapshotSHA256) != 64 || c.Measurements == nil || len(c.Measurements) > 500 || c.Observations == nil || len(c.Observations) > 1000 || len(c.Notes) > 2000 {
		return badCommand("Die Angaben zur Case-Prüfung sind unvollständig oder ungültig. Bitte neu laden.")
	}
	for _, ch := range c.SnapshotSHA256 {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			return badCommand("Die Daten der Case-Prüfung sind ungültig. Bitte neu laden.")
		}
	}
	seen := map[uuid.UUID]bool{}
	for _, m := range c.Measurements {
		if m.EquipmentID == uuid.Nil || seen[m.EquipmentID] || (m.Quantity != nil && (*m.Quantity < 0 || *m.Quantity > 1000000)) {
			return badCommand("Jedes Gerät darf nur einmal gezählt werden; Mengen müssen zwischen 0 und 1000000 liegen.")
		}
		seen[m.EquipmentID] = true
	}
	for _, o := range c.Observations {
		if (o.Kind != "barcode" && o.Kind != "rfid") || strings.TrimSpace(o.Value) == "" || len(o.Value) > 255 || o.Value != strings.TrimSpace(o.Value) || (o.EquipmentID != nil && *o.EquipmentID == uuid.Nil) {
			return badCommand("Ein gescannter Code ist ungültig. Bitte erneut scannen.")
		}
		if o.Kind == "rfid" {
			if o.Value != rfid.CanonicalTag(o.Value) || (o.EquipmentID != nil && (o.RFIDRevision == nil || *o.RFIDRevision < 0)) {
				return badCommand("Ein gescannter RFID-Tag ist ungültig. Bitte erneut scannen.")
			}
		} else if o.RFIDRevision != nil {
			return badCommand("Ein gescannter Barcode enthält ungültige Angaben. Bitte erneut scannen.")
		}
		if o.EquipmentID == nil && o.RFIDRevision != nil {
			return badCommand("Ein unbekannter Code enthält ungültige Angaben. Bitte erneut scannen.")
		}
	}
	return nil
}
func verifyCaseObservation(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, o rental.FlightcaseObservation) error {
	condition := `(barcode=$2 OR (loan_barcode=$2 AND is_active))`
	if o.Kind == "rfid" {
		condition = `(rfid_tag=$2 OR (loan_rfid=$2 AND is_active))`
	}
	rows, err := tx.Query(ctx, `SELECT id,rfid_revision FROM equipment WHERE tenant_id=$1 AND `+condition+` ORDER BY id FOR SHARE`, tenant, o.Value)
	if err != nil {
		return err
	}
	defer rows.Close()
	// A borrowed device may carry the code of an own one; the person chose.
	found := map[uuid.UUID]int64{}
	for rows.Next() {
		var id uuid.UUID
		var rev int64
		if err = rows.Scan(&id, &rev); err != nil {
			return err
		}
		found[id] = rev
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if o.EquipmentID == nil {
		if len(found) > 0 {
			return conflict("Ein zuvor unbekannter Code ist jetzt einem Gerät zugeordnet. Bitte erneut scannen.")
		}
		return nil
	}
	if revision, ok := found[*o.EquipmentID]; !ok || (o.Kind == "rfid" && revision != *o.RFIDRevision) {
		return conflict("Ein gescannter Code ist nicht mehr eindeutig zugeordnet. Bitte erneut scannen.")
	}
	return nil
}
func (r *RentalRepo) CheckFlightcase(ctx context.Context, tenant, actor, id uuid.UUID, c rental.FlightcaseCheck) (result *rental.FlightcaseReport, err error) {
	if err = ValidateFlightcaseCheck(c); err != nil {
		return
	}
	result = &rental.FlightcaseReport{}
	hash := countHash(actor, id, "check", c)
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		done, e := replayCase(ctx, tx, tenant, c.OperationID, hash, result)
		if e != nil || done {
			return e
		}
		snapshot, e := caseSnapshot(ctx, tx, tenant, id)
		if e != nil {
			return e
		}
		if !snapshot.Case.IsActive {
			return conflict("Das Case ist archiviert. Bitte ein aktives Case wählen.")
		}
		if snapshot.Case.Revision != c.ExpectedRevision || snapshot.SHA256 != c.SnapshotSHA256 {
			return conflict("Der Inhalt des Cases wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		measured := map[uuid.UUID]*int64{}
		for _, m := range c.Measurements {
			measured[m.EquipmentID] = m.Quantity
		}
		lines := map[uuid.UUID]rental.FlightcaseCheckLine{}
		for _, item := range snapshot.Items {
			q, exists := measured[item.EquipmentID]
			if !exists {
				return badCommand("Es fehlen Angaben zu einzelnen Positionen des Cases. Bitte neu laden und erneut prüfen.")
			}
			lines[item.EquipmentID] = rental.FlightcaseCheckLine{FlightcaseIdentity: item.FlightcaseIdentity, ExpectedQuantity: item.Quantity, ActualQuantity: q}
		}
		extraIDs := map[uuid.UUID]bool{}
		for _, m := range c.Measurements {
			if _, exists := lines[m.EquipmentID]; !exists {
				extraIDs[m.EquipmentID] = true
			}
		}
		for _, o := range c.Observations {
			if o.EquipmentID != nil {
				if _, exists := lines[*o.EquipmentID]; !exists {
					extraIDs[*o.EquipmentID] = true
				}
			}
		}
		ordered := []uuid.UUID{}
		for extra := range extraIDs {
			ordered = append(ordered, extra)
		}
		sort.Slice(ordered, func(i, j int) bool { return ordered[i].String() < ordered[j].String() })
		if len(lines)+len(ordered) > 500 {
			return badCommand("Die Prüfung umfasst mehr als 500 verschiedene Geräte. Bitte weniger Geräte scannen.")
		}
		for _, extra := range ordered {
			identity, e := caseIdentity(ctx, tx, tenant, extra)
			if e != nil {
				return e
			}
			lines[extra] = rental.FlightcaseCheckLine{FlightcaseIdentity: identity, ActualQuantity: measured[extra]}
		}
		for _, o := range c.Observations {
			if e = verifyCaseObservation(ctx, tx, tenant, o); e != nil {
				return e
			}
		}
		*result = rental.FlightcaseReport{ID: uuid.NewSHA1(tenant, []byte("flightcase-check:"+c.OperationID.String())), OperationID: c.OperationID, TenantID: tenant, CaseID: id, ActorID: actor, AcceptedAt: time.Now().UTC(), Status: "complete", Snapshot: snapshot, Lines: []rental.FlightcaseCheckLine{}, Observations: c.Observations, Notes: c.Notes}
		if len(snapshot.Items) == 0 {
			result.Status = "incomplete"
		}
		for _, line := range lines {
			if line.ActualQuantity == nil {
				result.Status = "incomplete"
			} else {
				delta := *line.ActualQuantity - line.ExpectedQuantity
				if delta < 0 {
					line.MissingQuantity = -delta
				}
				if delta > 0 {
					line.ExtraQuantity = delta
				}
				if delta != 0 {
					result.Status = "incomplete"
				}
			}
			result.Lines = append(result.Lines, line)
		}
		sort.Slice(result.Lines, func(i, j int) bool {
			return result.Lines[i].EquipmentID.String() < result.Lines[j].EquipmentID.String()
		})
		for _, o := range c.Observations {
			if o.EquipmentID == nil {
				result.Status = "incomplete"
			} else if lines[*o.EquipmentID].ExpectedQuantity == 0 {
				// A detected extra identifier is unresolved evidence even when a
				// manual zero was entered; it cannot silently produce a green check.
				result.Status = "incomplete"
			}
		}
		raw, _ := json.Marshal(result)
		var manifest map[string]json.RawMessage
		_ = json.Unmarshal(raw, &manifest)
		delete(manifest, "sha256")
		delete(manifest, "manifest_json")
		result.ManifestJSON, result.SHA256 = caseManifest(manifest)
		raw, e = json.Marshal(result)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO flightcase_checks(id,tenant_id,flightcase_id,operation_id,actor_id,accepted_at,result) VALUES($1,$2,$3,$4,$5,$6,$7)`, result.ID, tenant, id, c.OperationID, actor, result.AcceptedAt, raw)
		if e != nil {
			return e
		}
		return saveCaseOperation(ctx, tx, tenant, c.OperationID, hash, result)
	})
	return
}
