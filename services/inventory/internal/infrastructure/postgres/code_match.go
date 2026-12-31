package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// MatchCodes returns every device per code, so that the caller sees ambiguity.
// Devices on loan from partners are left out: checking them is up to their owner.
func (r *EquipmentRepo) MatchCodes(ctx context.Context, tenantID uuid.UUID, codes []string) ([]domain.CodeMatch, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT wanted.code, e.id, e.name, COALESCE(e.barcode, ''), COALESCE(e.serial_number, ''), COALESCE(e.sku, ''), e.quantity_total
		FROM equipment e
		CROSS JOIN LATERAL (VALUES (e.barcode), (e.serial_number), (e.sku)) AS own(code)
		JOIN unnest($2::text[]) AS wanted(code) ON lower(btrim(wanted.code)) = lower(btrim(own.code))
		WHERE e.tenant_id = $1 AND e.is_active AND e.loan_id IS NULL AND btrim(wanted.code) <> ''
		ORDER BY 1, 3, 2`, tenantID, codes)
	if err != nil {
		return nil, fmt.Errorf("equipment_repo: match_codes: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m domain.CodeMatch, err error) {
		return m, row.Scan(&m.Code, &m.ID, &m.Name, &m.Barcode, &m.SerialNumber, &m.SKU, &m.QuantityTotal)
	})
	if err != nil {
		return nil, fmt.Errorf("equipment_repo: match_codes: %w", err)
	}
	return found, nil
}
