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
	"strings"
)

func (r *RentalRepo) ListFlightcases(ctx context.Context, tenant uuid.UUID, page, perPage int, search, active string) (list []rental.FlightcaseHeader, total int64, err error) {
	list = []rental.FlightcaseHeader{}
	if page < 1 || page > 1000000 || perPage < 1 || perPage > 100 || len(search) > 255 || (active != "all" && active != "true" && active != "false") {
		err = badCommand("Die Seitenangabe oder der Filter ist ungültig. Bitte neu laden.")
		return
	}
	filter := `tenant_id=$1 AND ($2='' OR name ILIKE '%'||$2||'%' OR barcode ILIKE '%'||$2||'%') AND ($3='all' OR is_active=($3='true'))`
	err = r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM flightcases WHERE `+filter, tenant, search, active).Scan(&total)
	if err != nil {
		return
	}
	rows, e := r.pool.Query(ctx, `SELECT `+caseHeaderColumns+` FROM flightcases WHERE `+filter+` ORDER BY name,id LIMIT $4 OFFSET $5`, tenant, search, active, perPage, (page-1)*perPage)
	if e != nil {
		err = e
		return
	}
	defer rows.Close()
	for rows.Next() {
		c, e := scanCase(rows)
		if e != nil {
			err = e
			return
		}
		list = append(list, c)
	}
	err = rows.Err()
	return
}
func (r *RentalRepo) ResolveFlightcaseBarcode(ctx context.Context, tenant uuid.UUID, barcode string) (*rental.FlightcaseSnapshot, error) {
	barcode = strings.TrimSpace(barcode)
	if barcode == "" || len(barcode) > 255 {
		return nil, badCommand("Bitte einen Barcode scannen oder eingeben.")
	}
	var result rental.FlightcaseSnapshot
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM flightcases WHERE tenant_id=$1 AND barcode=$2 FOR UPDATE`, tenant, barcode).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperrors.ErrNotFound
			}
			return err
		}
		var err error
		result, err = caseSnapshot(ctx, tx, tenant, id)
		return err
	})
	return &result, err
}
func (r *RentalRepo) FlightcaseReport(ctx context.Context, tenant, id, reportID uuid.UUID) (*rental.FlightcaseReport, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT result FROM flightcase_checks WHERE tenant_id=$1 AND flightcase_id=$2 AND id=$3`, tenant, id, reportID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var result rental.FlightcaseReport
	err = json.Unmarshal(raw, &result)
	return &result, err
}
func (r *RentalRepo) FlightcaseReports(ctx context.Context, tenant, id uuid.UUID, page, perPage int) (list []rental.FlightcaseReport, total int64, err error) {
	list = []rental.FlightcaseReport{}
	if page < 1 || page > 1000000 || perPage < 1 || perPage > 100 {
		err = badCommand("Die Seitenangabe ist ungültig. Bitte neu laden.")
		return
	}
	var exists bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM flightcases WHERE tenant_id=$1 AND id=$2)`, tenant, id).Scan(&exists)
	if err != nil {
		return
	}
	if !exists {
		err = apperrors.ErrNotFound
		return
	}
	err = r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM flightcase_checks WHERE tenant_id=$1 AND flightcase_id=$2`, tenant, id).Scan(&total)
	if err != nil {
		return
	}
	rows, e := r.pool.Query(ctx, `SELECT result FROM flightcase_checks WHERE tenant_id=$1 AND flightcase_id=$2 ORDER BY accepted_at DESC,id LIMIT $3 OFFSET $4`, tenant, id, perPage, (page-1)*perPage)
	if e != nil {
		err = e
		return
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var item rental.FlightcaseReport
		if err = rows.Scan(&raw); err != nil {
			return
		}
		if err = json.Unmarshal(raw, &item); err != nil {
			return
		}
		list = append(list, item)
	}
	err = rows.Err()
	return
}
