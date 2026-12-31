package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// loanRow is a device of the loan as stored here.
type loanRow struct {
	id          uuid.UUID
	name        string
	total       int
	active      bool
	outstanding int
	// planned says whether the device was ever assigned to the loan's project.
	planned bool
}

const loanRows = `SELECT e.id,e.name,COALESCE(e.quantity_total,0),COALESCE(e.is_active,FALSE),
		COALESCE((SELECT SUM(a.checked_out-a.returned-a.returned_damaged) FROM rental_allocations a WHERE a.tenant_id=e.tenant_id AND a.equipment_id=e.id),0)::int,
		EXISTS(SELECT 1 FROM rental_allocations a WHERE a.tenant_id=e.tenant_id AND a.equipment_id=e.id AND a.project_id=$3)
	FROM equipment e WHERE e.tenant_id=$1 AND e.loan_id=$2 ORDER BY e.name,e.id`

func loadLoanRows(ctx context.Context, db database.DBTX, s domain.LoanSync) (map[uuid.UUID]loanRow, []uuid.UUID, error) {
	rows, err := db.Query(ctx, loanRows, s.TenantID, s.LoanID, s.ProjectID)
	if err != nil {
		return nil, nil, fmt.Errorf("loan_repo: devices: %w", err)
	}
	found, order := map[uuid.UUID]loanRow{}, []uuid.UUID{}
	_, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (_ struct{}, err error) {
		var r loanRow
		err = row.Scan(&r.id, &r.name, &r.total, &r.active, &r.outstanding, &r.planned)
		found[r.id], order = r, append(order, r.id)
		return
	})
	if err != nil {
		return nil, nil, fmt.Errorf("loan_repo: devices: %w", err)
	}
	return found, order, nil
}

// Sync brings the borrowed devices in line with what the partner reports. It can
// be repeated at any time; what is still in use here stays and is explained.
func (r *LoanRepo) Sync(ctx context.Context, s domain.LoanSync) ([]domain.LoanedDevice, error) {
	if err := validateLoan(s); err != nil {
		return nil, err
	}
	s.From, s.Until = s.From.UTC(), s.Until.UTC()
	wanted, assign := map[uuid.UUID]domain.LoanDevice{}, map[uuid.UUID]bool{}
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "loan:"+s.TenantID.String()+":"+s.LoanID.String()); err != nil {
			return err
		}
		stored, _, err := loadLoanRows(ctx, tx, s)
		if err != nil {
			return err
		}
		if err := shiftLoan(ctx, tx, s); err != nil {
			return err
		}
		for _, d := range s.Devices {
			id := loanEquipmentID(s.TenantID, s.LoanID, d.SourceID)
			wanted[id] = d
			row, known := stored[id]
			if d.Back && !known {
				continue
			}
			changed, err := saveLoanDevice(ctx, tx, s, d, id, row, known)
			if err != nil {
				return err
			}
			// Someone who took the device out of the project on purpose keeps it that way.
			assign[id] = !d.Back && (!row.planned || !row.active || changed)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	stored, order, err := loadLoanRows(ctx, r.pool, s)
	if err != nil {
		return nil, err
	}
	result := make([]domain.LoanedDevice, 0, len(order))
	for _, id := range order {
		row := stored[id]
		device, reported := wanted[id]
		answer := domain.LoanedDevice{EquipmentID: id, SourceID: device.SourceID, Name: row.name, Active: row.active, Outstanding: row.outstanding}
		var err error
		if assign[id] {
			err = r.assign(ctx, s, id, row.total)
		} else if row.active && (!reported || device.Back) {
			err = r.end(ctx, s, id, row, device.Back)
			answer.Active = err != nil
		}
		if answer.Note, err = refusal(err); err != nil {
			return nil, err
		}
		if answer.Active || reported {
			result = append(result, answer)
		}
	}
	return result, nil
}

// refusal turns an expected conflict into a note for the user; real failures are retried.
func refusal(err error) (string, error) {
	var known *apperrors.AppError
	if errors.As(err, &known) && known.HTTPStatus == 409 {
		return known.Message, nil
	}
	return "", err
}

// shiftLoan moves the reservations made for the loan along with its period.
func shiftLoan(ctx context.Context, tx pgx.Tx, s domain.LoanSync) error {
	_, err := tx.Exec(ctx, `UPDATE rental_allocations a SET starts_at=CASE WHEN a.checked_out>0 THEN LEAST(a.starts_at,$4) ELSE $4 END,ends_at=$5 FROM equipment e
		WHERE e.tenant_id=$1 AND e.loan_id=$2 AND (e.loan_from,e.loan_until) IS DISTINCT FROM ($4,$5) AND a.tenant_id=$1 AND a.equipment_id=e.id AND a.project_id=$3
			AND a.requirement_id IS NULL AND a.status<>'released' AND a.ends_at=e.loan_until AND (a.starts_at=e.loan_from OR a.checked_out>0)`,
		s.TenantID, s.LoanID, s.ProjectID, s.From, s.Until)
	return err
}

// saveLoanDevice creates or updates one device and reports a new quantity.
func saveLoanDevice(ctx context.Context, tx pgx.Tx, s domain.LoanSync, d domain.LoanDevice, id uuid.UUID, row loanRow, known bool) (bool, error) {
	name, partner, unit := strings.TrimSpace(d.Name), strings.TrimSpace(s.Partner), strings.TrimSpace(d.Unit)
	barcode, tag, serial := nilIfEmpty(d.Barcode), nilIfEmpty(rfid.CanonicalTag(d.RFIDTag)), nilIfEmpty(d.SerialNumber)
	if !known {
		if _, err := tx.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,unit,status,condition,quantity_total,quantity_available,rental_price_day,rental_price_week,replacement_value,purchase_price,custom_fields,is_active,kind,
				loan_id,loan_partner,loan_from,loan_until,loan_barcode,loan_rfid,loan_serial)
			VALUES($1,$2,$3,$4,'available','operational',$5,$5,0,0,0,0,'{}',TRUE,'device',$6,$7,$8,$9,$10,$11,$12)`,
			id, s.TenantID, name, unit, d.Quantity, s.LoanID, partner, s.From, s.Until, barcode, tag, serial); err != nil {
			return false, fmt.Errorf("loan_repo: create: %w", err)
		}
		return true, equipmentAudit(ctx, tx, s.TenantID, s.ActorID, id, "loan.received", map[string]any{"loan_id": s.LoanID, "partner": partner})
	}
	if _, err := tx.Exec(ctx, `UPDATE equipment SET name=$3,unit=$4,loan_partner=$5,loan_from=$6,loan_until=$7,loan_barcode=$8,loan_rfid=$9,loan_serial=$10,is_active=is_active OR $11,updated_at=NOW()
		WHERE tenant_id=$1 AND id=$2 AND (name,unit,loan_partner,loan_from,loan_until,loan_barcode,loan_rfid,loan_serial,is_active) IS DISTINCT FROM ($3,$4,$5,$6,$7,$8,$9,$10,is_active OR $11)`,
		s.TenantID, id, name, unit, partner, s.From, s.Until, barcode, tag, serial, !d.Back); err != nil {
		return false, fmt.Errorf("loan_repo: update: %w", err)
	}
	if d.Quantity == row.total {
		return false, nil
	}
	// Fewer pieces are only taken over while they are still in stock here.
	changed, err := tx.Exec(ctx, `UPDATE equipment SET quantity_total=quantity_total+$3::int,quantity_available=quantity_available+$3::int,updated_at=NOW()
		WHERE tenant_id=$1 AND id=$2 AND quantity_available+$3::int>=(SELECT COALESCE(SUM(l.quantity_available),0) FROM equipment_location_stock l WHERE l.tenant_id=$1 AND l.equipment_id=$2)`,
		s.TenantID, id, d.Quantity-row.total)
	if err != nil {
		return false, fmt.Errorf("loan_repo: quantity: %w", err)
	}
	return changed.RowsAffected() > 0, nil
}

// alwaysVerified is used because the federation-service checked the project when
// the loan was requested; the project gate still refuses a closed project.
func alwaysVerified(context.Context, string, uuid.UUID) error { return nil }

func (r *LoanRepo) assign(ctx context.Context, s domain.LoanSync, id uuid.UUID, quantity int) error {
	_, err := r.rentals.Execute(ctx, s.TenantID, s.ActorID, rental.Command{OperationID: uuid.New(), Action: rental.Allocate, EquipmentID: id, ProjectID: &s.ProjectID,
		Quantity: quantity, StartsAt: &s.From, EndsAt: &s.Until}, alwaysVerified)
	return err
}

// end archives a device that went back or was replaced, unless it is still in use.
func (r *LoanRepo) end(ctx context.Context, s domain.LoanSync, id uuid.UUID, row loanRow, back bool) error {
	if row.outstanding > 0 && back {
		return conflict("Der Partner hat die Rückgabe gebucht, bei Ihnen ist das Gerät noch ausgegeben. Bitte hier zurücknehmen.")
	}
	if row.outstanding > 0 {
		return conflict("Der Partner führt dieses Gerät nicht mehr in der Leihe, bei Ihnen ist es noch ausgegeben. Bitte hier zurücknehmen.")
	}
	var reserved bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND project_id=$3 AND requirement_id IS NULL AND checked_out=0 AND status<>'released')`, s.TenantID, id, s.ProjectID).Scan(&reserved); err != nil {
		return err
	}
	if reserved {
		if _, err := r.rentals.Execute(ctx, s.TenantID, s.ActorID, rental.Command{OperationID: uuid.New(), Action: rental.Release, EquipmentID: id, ProjectID: &s.ProjectID}, nil); err != nil {
			return err
		}
	}
	var elsewhere bool
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := lockedEquipment(ctx, tx, s.TenantID, id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND status<>'released' AND (checked_out=0 OR checked_out>returned+returned_damaged))`, s.TenantID, id).Scan(&elsewhere); err != nil {
			return err
		}
		if elsewhere {
			// From now on it cannot be used, so the other project shows a shortage.
			_, err := tx.Exec(ctx, `UPDATE equipment SET loan_from=LEAST(loan_from,NOW()-interval '1 minute'),loan_until=LEAST(loan_until,NOW()),updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, s.TenantID, id)
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM equipment_location_stock WHERE tenant_id=$1 AND equipment_id=$2`, s.TenantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE equipment SET is_active=FALSE,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, s.TenantID, id); err != nil {
			return err
		}
		return equipmentAudit(ctx, tx, s.TenantID, s.ActorID, id, "loan.ended", map[string]any{"loan_id": s.LoanID})
	})
	if err == nil && elsewhere {
		err = conflict("Das Gerät gehört nicht mehr zur Leihe, ist bei Ihnen aber noch für ein Projekt eingeplant. Bitte dort entfernen.")
	}
	return err
}
