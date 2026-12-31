package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sort"
	"strings"
	"time"
)

const caseHeaderColumns = `id,tenant_id,name,COALESCE(barcode,''),COALESCE(description,''),is_active,revision,created_at,updated_at`

func scanCase(row pgx.Row) (c rental.FlightcaseHeader, err error) {
	err = row.Scan(&c.ID, &c.TenantID, &c.Name, &c.Barcode, &c.Description, &c.IsActive, &c.Revision, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.ErrNotFound
	}
	return
}
func caseManifest(value any) (string, string) {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return string(raw), hex.EncodeToString(sum[:])
}
func caseLock(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID) error {
	if err := lockOtherOperation(ctx, tx, tenant, op); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "flightcase:"+tenant.String()+":"+op.String())
	return err
}
func replayCase(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID, hash string, target any) (bool, error) {
	if err := caseLock(ctx, tx, tenant, op); err != nil {
		return false, err
	}
	var saved string
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT command_hash,result FROM flightcase_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&saved, &raw)
	if err == nil {
		if saved != hash {
			return false, conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
		}
		return true, json.Unmarshal(raw, target)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var fenced bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM flightcase_resolutions WHERE tenant_id=$1 AND operation_id=$2)`, tenant, op).Scan(&fenced)
	if fenced {
		return false, conflict("Dieser Vorgang wurde abgebrochen. Bitte neu laden und erneut ausführen.")
	}
	return false, err
}
func saveCaseOperation(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID, hash string, result any) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO flightcase_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, op, hash, raw)
	return err
}
func caseIdentity(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (v rental.FlightcaseIdentity, err error) {
	v.EquipmentID = id
	v.RFID.EquipmentID = id
	err = tx.QueryRow(ctx, `SELECT name,COALESCE(barcode,''),NULLIF(rfid_tag,''),rfid_revision FROM equipment WHERE tenant_id=$1 AND id=$2 FOR SHARE`, tenant, id).Scan(&v.Name, &v.Barcode, &v.RFID.RFIDTag, &v.RFID.RFIDRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.ErrNotFound
	}
	return
}
func caseSnapshot(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (s rental.FlightcaseSnapshot, err error) {
	s.Case, err = scanCase(tx.QueryRow(ctx, `SELECT `+caseHeaderColumns+` FROM flightcases WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id))
	if err != nil {
		return
	}
	s.Items = []rental.FlightcaseSnapshotItem{}
	rows, e := tx.Query(ctx, `SELECT equipment_id,quantity FROM flightcase_items WHERE flightcase_id=$1 ORDER BY equipment_id`, id)
	if e != nil {
		err = e
		return
	}
	items := []rental.FlightcaseExpected{}
	for rows.Next() {
		var item rental.FlightcaseExpected
		if e = rows.Scan(&item.EquipmentID, &item.Quantity); e != nil {
			break
		}
		items = append(items, item)
	}
	if e == nil {
		e = rows.Err()
	}
	rows.Close()
	if e != nil {
		err = e
		return
	}
	if len(items) > 500 {
		err = conflict("Das Case enthält mehr als 500 Positionen. Bitte zuerst den Inhalt verkleinern.")
		return
	}
	for _, item := range items {
		var identity rental.FlightcaseIdentity
		identity, err = caseIdentity(ctx, tx, tenant, item.EquipmentID)
		if err != nil {
			return
		}
		if item.Quantity < 1 || item.Quantity > 1000000 {
			err = conflict("Im Inhalt des Cases steht eine ungültige Menge. Bitte den Inhalt korrigieren.")
			return
		}
		s.Items = append(s.Items, rental.FlightcaseSnapshotItem{FlightcaseIdentity: identity, Quantity: item.Quantity})
	}
	s.ManifestJSON, s.SHA256 = caseManifest(struct {
		Case  rental.FlightcaseHeader         `json:"case"`
		Items []rental.FlightcaseSnapshotItem `json:"items"`
	}{s.Case, s.Items})
	return
}
func (r *RentalRepo) FlightcaseSnapshot(ctx context.Context, tenant, id uuid.UUID) (s *rental.FlightcaseSnapshot, err error) {
	var value rental.FlightcaseSnapshot
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error { var e error; value, e = caseSnapshot(ctx, tx, tenant, id); return e })
	return &value, err
}
func ValidateFlightcaseCreate(c rental.FlightcaseCreate) error {
	if c.OperationID == uuid.Nil || strings.TrimSpace(c.Name) == "" || len(c.Name) > 255 || len(c.Barcode) > 255 || c.Barcode != strings.TrimSpace(c.Barcode) || len(c.Description) > 2000 || c.Items == nil || len(c.Items) > 500 {
		return badCommand("Die Angaben zum Case sind ungültig oder es sind mehr als 500 Positionen. Bitte prüfen.")
	}
	seen := map[uuid.UUID]bool{}
	for _, i := range c.Items {
		if i.EquipmentID == uuid.Nil || seen[i.EquipmentID] || i.Quantity < 1 || i.Quantity > 1000000 {
			return badCommand("Jedes Gerät darf im Case nur einmal vorkommen und braucht eine Menge von 1 bis 1000000.")
		}
		seen[i.EquipmentID] = true
	}
	return nil
}
func ValidateFlightcaseCommand(c rental.FlightcaseCommand) error {
	if c.OperationID == uuid.Nil || c.ExpectedRevision < 1 {
		return badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	switch c.Action {
	case "replace":
		return ValidateFlightcaseCreate(rental.FlightcaseCreate{OperationID: c.OperationID, Name: c.Name, Barcode: c.Barcode, Description: c.Description, Items: c.Items})
	case "archive":
		if c.Name != "" || c.Barcode != "" || c.Description != "" || c.Items != nil {
			return badCommand("Beim Archivieren können keine weiteren Angaben geändert werden.")
		}
		return nil
	}
	return badCommand("Diese Aktion ist für Cases nicht möglich.")
}
func replaceCaseItems(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, items []rental.FlightcaseExpected) error {
	ordered := append([]rental.FlightcaseExpected{}, items...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].EquipmentID.String() < ordered[j].EquipmentID.String() })
	for _, item := range ordered {
		if _, err := caseIdentity(ctx, tx, tenant, item.EquipmentID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM flightcase_items WHERE flightcase_id=$1`, id); err != nil {
		return err
	}
	for index, item := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO flightcase_items(id,flightcase_id,equipment_id,quantity,sort_order) VALUES($1,$2,$3,$4,$5)`, uuid.New(), id, item.EquipmentID, item.Quantity, index); err != nil {
			return err
		}
	}
	return nil
}
func (r *RentalRepo) CreateFlightcase(ctx context.Context, tenant, actor uuid.UUID, c rental.FlightcaseCreate) (result *rental.FlightcaseManagementResult, err error) {
	if err = ValidateFlightcaseCreate(c); err != nil {
		return
	}
	result = &rental.FlightcaseManagementResult{}
	hash := countHash(actor, uuid.Nil, "create", c)
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		done, e := replayCase(ctx, tx, tenant, c.OperationID, hash, result)
		if e != nil || done {
			return e
		}
		id := uuid.NewSHA1(tenant, []byte("flightcase:"+c.OperationID.String()))
		_, e = tx.Exec(ctx, `INSERT INTO flightcases(id,tenant_id,name,barcode,description,is_active) VALUES($1,$2,$3,NULLIF($4,''),$5,true)`, id, tenant, c.Name, c.Barcode, c.Description)
		if e != nil {
			return caseWriteError(e)
		}
		if e = replaceCaseItems(ctx, tx, tenant, id, c.Items); e != nil {
			return e
		}
		snapshot, e := caseSnapshot(ctx, tx, tenant, id)
		if e != nil {
			return e
		}
		*result = rental.FlightcaseManagementResult{OperationID: c.OperationID, ActorID: actor, Action: "create", AcceptedAt: time.Now().UTC(), Snapshot: snapshot}
		return saveCaseOperation(ctx, tx, tenant, c.OperationID, hash, result)
	})
	return
}
func (r *RentalRepo) ExecuteFlightcase(ctx context.Context, tenant, actor, id uuid.UUID, c rental.FlightcaseCommand) (result *rental.FlightcaseManagementResult, err error) {
	if err = ValidateFlightcaseCommand(c); err != nil {
		return
	}
	result = &rental.FlightcaseManagementResult{}
	hash := countHash(actor, id, c.Action, c)
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		done, e := replayCase(ctx, tx, tenant, c.OperationID, hash, result)
		if e != nil || done {
			return e
		}
		header, e := scanCase(tx.QueryRow(ctx, `SELECT `+caseHeaderColumns+` FROM flightcases WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id))
		if e != nil {
			return e
		}
		if header.Revision != c.ExpectedRevision {
			return conflict("Das Case wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if !header.IsActive {
			return conflict("Das Case ist archiviert. Bitte ein aktives Case wählen.")
		}
		if c.Action == "archive" {
			_, e = tx.Exec(ctx, `UPDATE flightcases SET is_active=false WHERE id=$1`, id)
		} else {
			_, e = tx.Exec(ctx, `UPDATE flightcases SET name=$2,barcode=NULLIF($3,''),description=$4 WHERE id=$1`, id, c.Name, c.Barcode, c.Description)
			if e == nil {
				e = replaceCaseItems(ctx, tx, tenant, id, c.Items)
			}
		}
		if e != nil {
			return caseWriteError(e)
		}
		snapshot, e := caseSnapshot(ctx, tx, tenant, id)
		if e != nil {
			return e
		}
		*result = rental.FlightcaseManagementResult{OperationID: c.OperationID, ActorID: actor, Action: c.Action, AcceptedAt: time.Now().UTC(), Snapshot: snapshot}
		return saveCaseOperation(ctx, tx, tenant, c.OperationID, hash, result)
	})
	return
}
