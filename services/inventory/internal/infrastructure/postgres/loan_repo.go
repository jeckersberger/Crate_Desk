package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// LoanRepo keeps devices of partner companies in the own stock and tells what
// has been lent to partners.
type LoanRepo struct {
	pool    *pgxpool.Pool
	rentals *RentalRepo
	shop    *ShopRepo
}

func NewLoanRepo(pool *pgxpool.Pool) *LoanRepo {
	return &LoanRepo{pool: pool, rentals: NewRentalRepo(pool), shop: NewShopRepo(pool)}
}

// loanColumns are the nullable loan fields of an equipment row.
type loanColumns struct {
	id                             *uuid.UUID
	partner, barcode, rfid, serial *string
	from, until                    *time.Time
}

func (c loanColumns) value() *domain.EquipmentLoan {
	if c.id == nil || c.partner == nil || c.from == nil || c.until == nil {
		return nil
	}
	text := func(value *string) string {
		if value == nil {
			return ""
		}
		return *value
	}
	return &domain.EquipmentLoan{ID: *c.id, Partner: *c.partner, From: *c.from, Until: *c.until, Barcode: text(c.barcode), RFIDTag: text(c.rfid), SerialNumber: text(c.serial)}
}

func loanedMasterdata(partner string) error {
	return conflict("Das ist ein Leihgerät von " + partner + ". Seine Angaben kommen von dort und können hier nicht geändert werden.")
}

// requireOwn refuses changes that only make sense for own stock.
func requireOwn(ctx context.Context, db database.DBTX, tenant uuid.UUID, ids ...uuid.UUID) error {
	var partner string
	err := db.QueryRow(ctx, `SELECT loan_partner FROM equipment WHERE tenant_id=$1 AND id=ANY($2) AND loan_id IS NOT NULL LIMIT 1`, tenant, ids).Scan(&partner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return loanedMasterdata(partner)
}

// Lent reports the own devices of a project for a partner. Consumables and
// devices borrowed from someone else are not part of a loan.
func (r *LoanRepo) Lent(ctx context.Context, tenant, project uuid.UUID) ([]domain.LentDevice, error) {
	rows, err := r.pool.Query(ctx, `SELECT e.id,e.equipment_type_id,e.name,e.unit,COALESCE(e.barcode,''),COALESCE(e.rfid_tag,''),COALESCE(e.serial_number,''),
			SUM(CASE WHEN a.status='released' THEN a.checked_out ELSE a.quantity END)::int,SUM(a.checked_out)::int,SUM(a.returned+a.returned_damaged)::int,SUM(a.returned_damaged)::int
		FROM rental_allocations a JOIN equipment e ON e.tenant_id=a.tenant_id AND e.id=a.equipment_id
		WHERE a.tenant_id=$1 AND a.project_id=$2 AND (a.status<>'released' OR a.checked_out>0) AND e.kind='device' AND e.loan_id IS NULL
		GROUP BY e.id ORDER BY e.name,e.id LIMIT 1001`, tenant, project)
	if err != nil {
		return nil, fmt.Errorf("loan_repo: lent: %w", err)
	}
	devices, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (d domain.LentDevice, err error) {
		err = row.Scan(&d.EquipmentID, &d.TypeID, &d.Name, &d.Unit, &d.Barcode, &d.RFIDTag, &d.SerialNumber, &d.Quantity, &d.CheckedOut, &d.Returned, &d.Damaged)
		d.RFIDTag = rfid.CanonicalTag(d.RFIDTag)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("loan_repo: lent: %w", err)
	}
	return devices, nil
}

// loanEquipmentID is the same for every report about a device, so repeated
// messages find it again. It never equals an ID of the partner.
func loanEquipmentID(tenant, loan, source uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("loan-device:"+tenant.String()+":"+loan.String()+":"+source.String()))
}

func validateLoan(s domain.LoanSync) error {
	if s.TenantID == uuid.Nil || s.ActorID == uuid.Nil || s.LoanID == uuid.Nil || s.ProjectID == uuid.Nil || !s.Until.After(s.From) || !validText(s.Partner, 255, true) || len(s.Devices) > 1000 {
		return apperrors.ErrBadRequest
	}
	seen := map[uuid.UUID]bool{}
	for _, d := range s.Devices {
		if d.SourceID == uuid.Nil || seen[d.SourceID] || d.Quantity < 1 || d.Quantity > 100000 || !validText(d.Name, 255, true) || !validText(d.Unit, 20, true) ||
			!validText(d.Barcode, 255, false) || !validText(d.RFIDTag, 255, false) || !validText(d.SerialNumber, 255, false) {
			return apperrors.ErrBadRequest
		}
		seen[d.SourceID] = true
	}
	return nil
}
