package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// equipmentUsage counts every calendar day (Europe/Berlin) an allocation touches;
// its end is exclusive. Without a planned time the booked issue and return count.
// Material that is still out counts until today, even past its planned end.
// More units than owned (sub-rented or corrected stock) never exceed the stock.
const equipmentUsage = `
	WITH period AS (
		SELECT $2::date AS first, LEAST($3::date, $4::date) AS last
	), segments AS (
		SELECT a.equipment_id, a.project_id, s.units,
			COALESCE((a.starts_at AT TIME ZONE 'Europe/Berlin')::date, moved.issued) AS first,
			CASE WHEN s.still_out THEN GREATEST($4::date, ((a.ends_at - interval '1 microsecond') AT TIME ZONE 'Europe/Berlin')::date)
				ELSE COALESCE(((a.ends_at - interval '1 microsecond') AT TIME ZONE 'Europe/Berlin')::date, moved.returned) END AS last
		FROM rental_allocations a
		CROSS JOIN LATERAL (VALUES (a.returned + a.returned_damaged, false), (a.checked_out - a.returned - a.returned_damaged, true)) s(units, still_out)
		LEFT JOIN LATERAL (
			SELECT MIN((h.created_at AT TIME ZONE 'Europe/Berlin')::date) FILTER (WHERE h.action='rental.checkout') AS issued,
				MAX((h.created_at AT TIME ZONE 'Europe/Berlin')::date) FILTER (WHERE h.action='rental.checkin') AS returned
			FROM equipment_history h
			WHERE (a.starts_at IS NULL OR a.ends_at IS NULL) AND h.tenant_id=a.tenant_id AND h.equipment_id=a.equipment_id
				AND h.action IN ('rental.checkout','rental.checkin') AND h.details->'command'->>'project_id'=a.project_id::text
		) moved ON TRUE
		WHERE a.tenant_id=$1 AND s.units>0
	), days AS (
		SELECT s.equipment_id, d.day, SUM(s.units) AS units
		FROM segments s CROSS JOIN period p
		CROSS JOIN LATERAL generate_series(GREATEST(s.first,p.first)::timestamp, LEAST(s.last,p.last)::timestamp, interval '1 day') d(day)
		GROUP BY 1,2
	), projects AS (
		SELECT s.equipment_id, COUNT(DISTINCT s.project_id) AS projects FROM segments s CROSS JOIN period p
		WHERE s.first<=p.last AND s.last>=p.first GROUP BY 1
	), damage AS (
		SELECT h.equipment_id, SUM(COALESCE(h.details->'command'->>'quantity', h.details->>'quantity')::bigint) AS units
		FROM equipment_history h
		WHERE h.tenant_id=$1 AND (h.created_at AT TIME ZONE 'Europe/Berlin')::date BETWEEN $2::date AND $3::date
			AND (h.action='rental.checkin' AND h.details->'command'->>'disposition'='damaged'
				OR h.action IN ('warehouse.block_stock','warehouse.receive_stock') AND h.details->>'stock_class'='blocked')
		GROUP BY 1
	), stock AS (
		SELECT e.*, GREATEST(COALESCE(e.quantity_total,0),0)::bigint AS units,
			GREATEST(p.first, COALESCE((e.created_at AT TIME ZONE 'Europe/Berlin')::date, p.first)) AS since, p.last
		FROM equipment e CROSS JOIN period p WHERE e.tenant_id=$1
	)
	SELECT e.id, e.name, COALESCE(e.loan_partner,''), COALESCE(e.is_active,true), e.units, COALESCE(e.rental_price_day,0)::bigint, COALESCE(e.purchase_price,0)::bigint,
		rented.days, GREATEST(e.units*GREATEST(e.last-e.since+1,0), rented.days),
		COALESCE(projects.projects,0), COALESCE(damage.units,0)::bigint
	FROM stock e
	CROSS JOIN LATERAL (SELECT COALESCE(SUM(LEAST(d.units, GREATEST(e.units,1))),0)::bigint AS days FROM days d WHERE d.equipment_id=e.id) rented
	LEFT JOIN projects ON projects.equipment_id=e.id
	LEFT JOIN damage ON damage.equipment_id=e.id
	WHERE COALESCE(e.is_active,true) OR rented.days>0 OR damage.units>0
	ORDER BY rented.days DESC, e.name, e.id`

// EquipmentUsage reports all devices for the inclusive period.
func (r *RentalRepo) EquipmentUsage(ctx context.Context, tenant uuid.UUID, from, to, today string) ([]domain.EquipmentUsage, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	rows, err := r.pool.Query(ctx, equipmentUsage, tenant, from, to, today)
	if err != nil {
		return nil, fmt.Errorf("report_repo: %w", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (u domain.EquipmentUsage, err error) {
		err = row.Scan(&u.EquipmentID, &u.Name, &u.LoanPartner, &u.IsActive, &u.QuantityTotal, &u.RentalPriceDay, &u.PurchasePrice, &u.RentalDays, &u.PossibleDays, &u.Projects, &u.Damaged)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("report_repo: %w", err)
	}
	return result, nil
}

// OutstandingRentals lists issued material past its planned end, oldest first,
// and material without a planned end; there the project decides.
func (r *RentalRepo) OutstandingRentals(ctx context.Context, tenant uuid.UUID) ([]domain.OutstandingRental, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	rows, err := r.pool.Query(ctx, `SELECT a.equipment_id, e.name, a.project_id, SUM(a.checked_out-a.returned-a.returned_damaged)::bigint, a.ends_at
		FROM rental_allocations a JOIN equipment e ON e.id=a.equipment_id AND e.tenant_id=a.tenant_id
		WHERE a.tenant_id=$1 AND a.checked_out>a.returned+a.returned_damaged AND (a.ends_at IS NULL OR a.ends_at<=NOW())
		GROUP BY a.equipment_id, e.name, a.project_id, a.ends_at ORDER BY a.ends_at NULLS LAST, e.name, a.project_id`, tenant)
	if err != nil {
		return nil, fmt.Errorf("report_repo: %w", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (o domain.OutstandingRental, err error) {
		err = row.Scan(&o.EquipmentID, &o.EquipmentName, &o.ProjectID, &o.Quantity, &o.EndsAt)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("report_repo: %w", err)
	}
	return result, nil
}
