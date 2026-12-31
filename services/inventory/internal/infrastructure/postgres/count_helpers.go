package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"strings"
	"time"
)

func ValidateCountCreate(c rental.CountCreate) error {
	if c.OperationID == uuid.Nil || len(c.LocationIDs) < 1 || len(c.LocationIDs) > rental.CountMaxLocations || len(c.Notes) > 2000 {
		return badCommand("Bitte 1 bis 50 verschiedene Lagerplätze wählen; die Notiz darf höchstens 2000 Zeichen lang sein.")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range c.LocationIDs {
		key := uuid.Nil
		if id != nil {
			key = *id
			if key == uuid.Nil {
				return badCommand("Ein Lagerplatz ist ungültig. Bitte die Auswahl prüfen.")
			}
		}
		if seen[key] {
			return badCommand("Ein Lagerplatz ist doppelt ausgewählt.")
		}
		seen[key] = true
	}
	if c.EquipmentIDs != nil && (len(c.EquipmentIDs) == 0 || len(c.EquipmentIDs) > rental.CountMaxEquipment) {
		return badCommand("Bitte 1 bis 500 Geräte auswählen oder alle Geräte zählen.")
	}
	seen = map[uuid.UUID]bool{}
	for _, id := range c.EquipmentIDs {
		if id == uuid.Nil || seen[id] {
			return badCommand("Ein Gerät ist ungültig oder doppelt ausgewählt.")
		}
		seen[id] = true
	}
	if len(c.EquipmentIDs)*len(c.LocationIDs) > rental.CountMaxLines {
		return badCommand("Die Inventur umfasst mehr als 5000 Positionen. Bitte weniger Geräte oder Lagerplätze auswählen.")
	}
	return nil
}
func ValidateCountCommand(c rental.CountCommand) error {
	if c.OperationID == uuid.Nil || c.ExpectedRevision == nil || *c.ExpectedRevision < 1 || *c.ExpectedRevision == 9223372036854775807 || len(c.Notes) > 2000 || len(c.Reason) > 2000 {
		return badCommand("Die Angaben sind unvollständig, oder Notiz oder Grund ist länger als 2000 Zeichen. Bitte prüfen.")
	}
	if c.EquipmentID != nil && *c.EquipmentID == uuid.Nil {
		return badCommand("Das Gerät ist ungültig. Bitte die Auswahl prüfen.")
	}
	if c.LocationID != nil && *c.LocationID == uuid.Nil {
		return badCommand("Der Lagerplatz ist ungültig. Bitte die Auswahl prüfen.")
	}
	switch c.Action {
	case "measure":
		if c.EquipmentID == nil || c.MeasuredAvailable == nil || c.MeasuredBlocked == nil {
			return badCommand("Bitte Gerät, Lagerplatz und beide gezählten Mengen (verfügbar und gesperrt) angeben.")
		}
		for _, q := range []*int64{c.MeasuredAvailable, c.MeasuredBlocked} {
			if *q < 0 || *q > 2147483647 {
				return badCommand("Gezählte Mengen müssen ganze Zahlen ab 0 sein.")
			}
		}
	case "include_equipment", "recount_equipment":
		if c.EquipmentID == nil || c.LocationID != nil || c.MeasuredAvailable != nil || c.MeasuredBlocked != nil {
			return badCommand("Zum Hinzufügen oder Neuzählen dürfen nur Gerät und Grund angegeben werden.")
		}
	case "complete", "cancel":
		if strings.TrimSpace(c.Reason) == "" || c.EquipmentID != nil || c.LocationID != nil || c.MeasuredAvailable != nil || c.MeasuredBlocked != nil {
			return badCommand("Zum Abschließen oder Abbrechen bitte nur einen Grund angeben.")
		}
	default:
		return badCommand("Diese Aktion ist für Inventuren nicht möglich.")
	}
	return nil
}
func countHash(actor, id uuid.UUID, action string, body any) string {
	raw, _ := json.Marshal(struct {
		ActorID, CountID uuid.UUID
		Action           string
		Body             any
	}{actor, id, action, body})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func replayCount(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID, hash string) (*rental.CountResult, error) {
	if err := lockOtherOperation(ctx, tx, tenant, op); err != nil {
		return nil, err
	}
	var savedHash string
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT command_hash,result FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&savedHash, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		var fenced bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM stock_count_resolutions WHERE tenant_id=$1 AND operation_id=$2 AND outcome='cancelled')`, tenant, op).Scan(&fenced)
		if err != nil {
			return nil, err
		}
		if fenced {
			return nil, conflict("Dieser Vorgang wurde abgebrochen. Bitte neu laden und erneut ausführen.")
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if savedHash != hash {
		return nil, conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
	}
	var result rental.CountResult
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
func saveCountLine(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, line rental.CountLine) error {
	raw, err := json.Marshal(line)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO stock_count_lines(tenant_id,count_id,equipment_id,location_id,line) VALUES($1,$2,$3,$4,$5) ON CONFLICT(tenant_id,count_id,equipment_id,location_id) DO UPDATE SET line=EXCLUDED.line`, tenant, id, line.EquipmentID, line.LocationID, raw)
	return err
}
func freezeCountEquipment(ctx context.Context, tx pgx.Tx, tenant, id, equipment uuid.UUID, locations []*uuid.UUID, now time.Time) ([]rental.CountLine, error) {
	s, err := stockLocked(ctx, tx, tenant, equipment, now)
	if err == nil {
		err = requireOwn(ctx, tx, tenant, equipment)
	}
	if err != nil {
		return nil, err
	}
	if s.ReconciliationRequired {
		return nil, conflict("Der Bestand von Gerät " + equipment.String() + " ist nicht stimmig. Bitte vor der Inventur den Bestand prüfen und korrigieren.")
	}
	e := rental.CountEquipment{EquipmentID: equipment, FrozenAt: now, Baseline: s}
	e.RFID = &rfid.Snapshot{EquipmentID: equipment}
	if err = tx.QueryRow(ctx, `SELECT name,COALESCE(barcode,''),rfid_revision,NULLIF(rfid_tag,'') FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, equipment).Scan(&e.Name, &e.Barcode, &e.RFID.RFIDRevision, &e.RFID.RFIDTag); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(e)
	if _, err = tx.Exec(ctx, `INSERT INTO stock_count_equipment(tenant_id,count_id,equipment_id,baseline) VALUES($1,$2,$3,$4) ON CONFLICT(tenant_id,count_id,equipment_id) DO UPDATE SET baseline=EXCLUDED.baseline`, tenant, id, equipment, raw); err != nil {
		return nil, err
	}
	lines := []rental.CountLine{}
	for _, location := range locations {
		line := rental.CountLine{EquipmentID: equipment, LocationID: location, ExpectedStockRevision: s.StockRevision, ExpectedAvailable: locationQuantity(s, location, "available"), ExpectedBlocked: locationQuantity(s, location, "blocked")}
		if err = saveCountLine(ctx, tx, tenant, id, line); err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, nil
}
func saveCountReceipt(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, hash string, result *rental.CountResult, command any, before []rental.CountLine, baseline *rental.CountEquipment) error {
	header, _ := json.Marshal(result.Check)
	raw, _ := json.Marshal(result)
	var completion any
	if result.Action == "complete" {
		completion = raw
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_counts SET header=$3,completion=COALESCE($4::jsonb,completion) WHERE tenant_id=$1 AND id=$2`, tenant, result.CountID, header, completion); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, result.OperationID, hash, raw); err != nil {
		return err
	}
	audit, _ := json.Marshal(struct {
		Command  any                    `json:"command"`
		Before   []rental.CountLine     `json:"before_lines"`
		Baseline *rental.CountEquipment `json:"before_equipment"`
		Result   *rental.CountResult    `json:"result"`
	}{command, before, baseline, result})
	_, err := tx.Exec(ctx, `INSERT INTO stock_count_audit(tenant_id,count_id,operation_id,actor_id,action,payload) VALUES($1,$2,$3,$4,$5,$6)`, tenant, result.CountID, result.OperationID, result.ActorID, result.Action, audit)
	return err
}
