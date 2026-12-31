package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sort"
	"time"
)

func (r *RentalRepo) CreateCount(ctx context.Context, tenant, actor uuid.UUID, c rental.CountCreate, verify RentalVerifier) (*rental.CountResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if err := ValidateCountCreate(c); err != nil {
		return nil, err
	}
	id := uuid.NewSHA1(tenant, []byte("stock-count:"+c.OperationID.String()))
	hash := countHash(actor, id, "create", c)
	var result *rental.CountResult
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		result, err = replayCount(ctx, tx, tenant, c.OperationID, hash)
		if err != nil || result != nil {
			return err
		}
		for _, location := range c.LocationIDs {
			if err := verifyLocation(ctx, verify, location, true); err != nil {
				return err
			}
		}
		ids := append([]uuid.UUID{}, c.EquipmentIDs...)
		mode := "subset"
		if c.EquipmentIDs == nil {
			mode = "all"
			rows, err := tx.Query(ctx, `SELECT id FROM equipment WHERE tenant_id=$1 AND loan_id IS NULL ORDER BY id LIMIT 501 FOR UPDATE`, tenant)
			if err != nil {
				return err
			}
			for rows.Next() {
				var equipment uuid.UUID
				if err := rows.Scan(&equipment); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, equipment)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return err
			}
		}
		if len(ids) < 1 {
			return badCommand("Für diese Auswahl gibt es keine Geräte zu zählen. Bitte die Auswahl ändern.")
		}
		if len(ids) > rental.CountMaxEquipment || len(ids)*len(c.LocationIDs) > rental.CountMaxLines {
			return badCommand("Die Inventur umfasst mehr als 500 Geräte oder 5000 Positionen. Bitte weniger Geräte auswählen.")
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
		now := time.Now().UTC()
		header := rental.CountHeader{ID: id, TenantID: tenant, Status: "in_progress", Revision: 1, LocationIDs: c.LocationIDs, ScopeMode: mode, EquipmentCount: len(ids), LineCount: len(ids) * len(c.LocationIDs), CreatedBy: actor, CreatedAt: now, Notes: c.Notes}
		raw, _ := json.Marshal(header)
		if _, err := tx.Exec(ctx, `INSERT INTO stock_counts(tenant_id,id,header) VALUES($1,$2,$3)`, tenant, id, raw); err != nil {
			return err
		}
		for _, equipment := range ids {
			if _, err := freezeCountEquipment(ctx, tx, tenant, id, equipment, c.LocationIDs, now); err != nil {
				return err
			}
		}
		result = &rental.CountResult{OperationID: c.OperationID, Action: "create", CountID: id, ActorID: actor, AcceptedAt: now, Check: header, Lines: []rental.CountLine{}, Changes: []rental.CountStockChange{}}
		return saveCountReceipt(ctx, tx, tenant, hash, result, c, nil, nil)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (r *RentalRepo) ExecuteCount(ctx context.Context, tenant, actor, id uuid.UUID, c rental.CountCommand, verify RentalVerifier) (*rental.CountResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if id == uuid.Nil {
		return nil, badCommand("Bitte eine Inventur auswählen.")
	}
	if err := ValidateCountCommand(c); err != nil {
		return nil, err
	}
	hash := countHash(actor, id, c.Action, c)
	var result *rental.CountResult
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		result, err = replayCount(ctx, tx, tenant, c.OperationID, hash)
		if err != nil || result != nil {
			return err
		}
		header, _, err := countHeader(ctx, tx, tenant, id, true)
		if err != nil {
			return err
		}
		if header.Revision != *c.ExpectedRevision {
			return conflict("Die Inventur wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if header.Status != "in_progress" {
			return conflict("Die Inventur ist bereits abgeschlossen oder abgebrochen.")
		}
		now := time.Now().UTC()
		result = &rental.CountResult{OperationID: c.OperationID, Action: c.Action, CountID: id, ActorID: actor, AcceptedAt: now, Reason: c.Reason, Check: header, Lines: []rental.CountLine{}, Changes: []rental.CountStockChange{}}
		var before []rental.CountLine
		var previous *rental.CountEquipment
		switch c.Action {
		case "measure":
			lines, err := countLines(ctx, tx, tenant, id, c.EquipmentID)
			if err != nil {
				return err
			}
			found := false
			for _, line := range lines {
				if !sameCountLocation(line.LocationID, c.LocationID) {
					continue
				}
				found = true
				before = append(before, line)
				if line.MeasuredAvailable == nil {
					result.Check.MeasuredLineCount++
				}
				line.MeasuredAvailable = c.MeasuredAvailable
				line.MeasuredBlocked = c.MeasuredBlocked
				line.RecordedBy = &actor
				line.RecordedAt = &now
				line.Notes = c.Notes
				if err := saveCountLine(ctx, tx, tenant, id, line); err != nil {
					return err
				}
				result.Lines = append(result.Lines, line)
				break
			}
			if !found {
				return conflict("Dieses Gerät oder dieser Lagerplatz gehört nicht zur Inventur. Bitte das Gerät zuerst hinzufügen.")
			}
		case "include_equipment", "recount_equipment":
			equipment, err := countEquipment(ctx, tx, tenant, id)
			if err != nil {
				return err
			}
			for _, e := range equipment {
				if e.EquipmentID == *c.EquipmentID {
					copy := e
					previous = &copy
					break
				}
			}
			if c.Action == "include_equipment" {
				if previous != nil {
					return conflict("Das Gerät ist bereits in der Inventur. Bitte „Equipment erneut zählen“ wählen.")
				}
				if header.EquipmentCount >= rental.CountMaxEquipment || header.LineCount+len(header.LocationIDs) > rental.CountMaxLines {
					return badCommand("Die Inventur ist voll. Bitte für weitere Geräte eine neue Inventur anlegen.")
				}
				result.Check.EquipmentCount++
				result.Check.LineCount += len(header.LocationIDs)
			} else {
				if previous == nil {
					return conflict("Das Gerät gehört nicht zu dieser Inventur.")
				}
				before, err = countLines(ctx, tx, tenant, id, c.EquipmentID)
				if err != nil {
					return err
				}
				for _, line := range before {
					if line.MeasuredAvailable != nil {
						result.Check.MeasuredLineCount--
					}
				}
			}
			for _, location := range header.LocationIDs {
				if err := verifyLocation(ctx, verify, location, true); err != nil {
					return err
				}
			}
			result.Lines, err = freezeCountEquipment(ctx, tx, tenant, id, *c.EquipmentID, header.LocationIDs, now)
			if err != nil {
				return err
			}
		case "cancel":
			result.Check.Status = "cancelled"
			result.Check.CompletedBy = &actor
			result.Check.CompletedAt = &now
		case "complete":
			if err := completeCountStock(ctx, tx, tenant, result, verify); err != nil {
				return err
			}
			result.Check.Status = "completed"
			result.Check.CompletedBy = &actor
			result.Check.CompletedAt = &now
		}
		result.Check.Revision++
		if err := saveCountReceipt(ctx, tx, tenant, hash, result, c, before, previous); err != nil {
			return err
		}
		if c.Action == "complete" {
			raw, _ := json.Marshal(result)
			_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,'stock.count_completed',$4)`, uuid.New(), tenant, c.OperationID, raw)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func sameCountLocation(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
