package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const (
	stockListLow = `EXISTS(SELECT 1 FROM low_stock low WHERE low.tenant_id=e.tenant_id AND low.equipment_id=e.id)`
	// Issued is the residual of the ledger, so it always adds up with the other columns.
	stockListIssued = `GREATEST(COALESCE(e.quantity_total,0)-COALESCE(e.quantity_available,0)-e.quantity_blocked-e.quantity_in_transit,0)`
	stockListStatus = `CASE
		WHEN COALESCE(e.quantity_available,0)=0 AND (e.kind='consumable' OR e.minimum_stock>0 OR COALESCE(e.quantity_total,0)=0) THEN 'empty'
		WHEN ` + stockListLow + ` THEN 'low'
		WHEN COALESCE(e.quantity_available,0)=0 THEN 'out'
		ELSE 'ok' END`
)

var stockListSorts = map[string]string{
	"name": "lower(e.name)", "sku": "lower(COALESCE(e.sku,''))", "category": "lower(COALESCE(c.name,''))",
	"in_stock": "COALESCE(e.quantity_available,0)", "issued": stockListIssued, "blocked": "e.quantity_blocked",
	"minimum": "e.minimum_stock", "status": "CASE " + stockListStatus + " WHEN 'empty' THEN 0 WHEN 'low' THEN 1 WHEN 'out' THEN 2 ELSE 3 END",
}

// ValidStockSort reports whether the stock list can be sorted by that column.
func ValidStockSort(sort string) bool { return stockListSorts[sort] != "" }

// SyncPlaces takes over the current places of a tenant from the warehouse service.
func (r *RentalRepo) SyncPlaces(ctx context.Context, tenant uuid.UUID, places []domain.StockPlace) error {
	if tenant == uuid.Nil {
		return apperrors.ErrUnauthorized
	}
	raw, err := json.Marshal(places)
	if err != nil {
		return err
	}
	// Places are never removed there, only deactivated; unchanged rows stay untouched.
	_, err = r.pool.Exec(ctx, `INSERT INTO stock_places(tenant_id,location_id,code,warehouse_id,warehouse_name,is_active)
		SELECT $1,p.location_id,p.code,p.warehouse_id,COALESCE(p.warehouse_name,''),COALESCE(p.is_active,true)
		  FROM jsonb_to_recordset($2::jsonb) AS p(location_id uuid,code text,warehouse_id uuid,warehouse_name text,is_active boolean)
		 ORDER BY p.location_id
		ON CONFLICT(tenant_id,location_id) DO UPDATE SET code=EXCLUDED.code,warehouse_id=EXCLUDED.warehouse_id,warehouse_name=EXCLUDED.warehouse_name,is_active=EXCLUDED.is_active
		 WHERE ROW(stock_places.code,stock_places.warehouse_id,stock_places.warehouse_name,stock_places.is_active) IS DISTINCT FROM ROW(EXCLUDED.code,EXCLUDED.warehouse_id,EXCLUDED.warehouse_name,EXCLUDED.is_active)`, tenant, raw)
	return err
}

// ListStock returns one page of articles with their places: one query for the
// page, one for its places and one for its minimums, whatever the page size.
func (r *RentalRepo) ListStock(ctx context.Context, tenant uuid.UUID, f domain.StockListFilter) ([]domain.StockListItem, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	order, ok := stockListSorts[f.Sort]
	if !ok || f.Page < 1 || f.Page > 1000000 || f.PerPage < 1 || f.PerPage > 100 {
		return nil, 0, badCommand("Die Sortierung oder die Seite ist ungültig. Bitte neu laden.")
	}
	args := []any{tenant}
	add := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}
	where := []string{"e.tenant_id=$1", "e.is_active"}
	if search := strings.TrimSpace(f.Search); search != "" {
		p := add("%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search) + "%")
		where = append(where, fmt.Sprintf("(e.name ILIKE %[1]s OR e.sku ILIKE %[1]s OR e.barcode ILIKE %[1]s OR e.loan_barcode ILIKE %[1]s OR e.serial_number ILIKE %[1]s OR EXISTS(SELECT 1 FROM jsonb_each_text(CASE WHEN jsonb_typeof(e.custom_fields)='object' THEN e.custom_fields ELSE '{}' END) f WHERE f.value ILIKE %[1]s))", p))
	}
	if f.CategoryID != nil {
		where = append(where, "e.category_id="+add(*f.CategoryID))
	}
	if f.Kind != "" {
		where = append(where, "e.kind="+add(f.Kind))
	}
	if f.Low {
		where = append(where, stockListLow)
	}
	selection := "NULL::bigint"
	if f.WarehouseID != nil || f.LocationID != nil {
		var place, minimum string
		if f.LocationID != nil {
			place, minimum = "l.location_id="+add(*f.LocationID), "FALSE"
		} else {
			w := add(*f.WarehouseID)
			place = "p.warehouse_id=" + w
			// An article that should be there but is used up belongs in the building's list, too.
			minimum = "EXISTS(SELECT 1 FROM equipment_warehouse_minimums m WHERE m.tenant_id=e.tenant_id AND m.equipment_id=e.id AND m.warehouse_id=" + w + ")"
		}
		from := ` FROM equipment_location_stock l LEFT JOIN stock_places p ON p.tenant_id=l.tenant_id AND p.location_id=l.location_id WHERE l.tenant_id=e.tenant_id AND l.equipment_id=e.id AND ` + place
		selection = `(SELECT COALESCE(SUM(l.quantity_available),0)::bigint` + from + `)`
		where = append(where, `(EXISTS(SELECT 1`+from+` AND (l.quantity_available>0 OR l.quantity_blocked>0)) OR `+minimum+`)`)
	}
	condition := strings.Join(where, " AND ")
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM equipment e WHERE `+condition, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	direction := " ASC"
	if f.Descending {
		direction = " DESC"
	}
	rows, err := r.pool.Query(ctx, `SELECT e.id,e.name,COALESCE(e.sku,''),COALESCE(e.barcode,e.loan_barcode,''),COALESCE(e.loan_partner,''),e.kind,e.unit,e.category_id,COALESCE(c.name,''),
		COALESCE(e.quantity_available,0)::bigint,`+stockListIssued+`::bigint,e.quantity_blocked::bigint,e.quantity_in_transit::bigint,e.minimum_stock::bigint,`+stockListStatus+`,`+selection+`
		FROM equipment e LEFT JOIN categories c ON c.tenant_id=e.tenant_id AND c.id=e.category_id
		WHERE `+condition+` ORDER BY `+order+direction+`,lower(e.name),e.id LIMIT `+add(f.PerPage)+` OFFSET `+add((f.Page-1)*f.PerPage), args...)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.StockListItem, error) {
		item := domain.StockListItem{Places: []domain.StockListPlace{}, Minimums: []domain.StockWarehouseMinimum{}}
		err := row.Scan(&item.EquipmentID, &item.Name, &item.SKU, &item.Barcode, &item.LoanPartner, &item.Kind, &item.Unit, &item.CategoryID, &item.CategoryName,
			&item.InStock, &item.Issued, &item.Blocked, &item.InTransit, &item.MinimumStock, &item.Status, &item.InSelection)
		item.Unassigned = item.InStock
		return item, err
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, r.addStockPlaces(ctx, tenant, items)
}

func (r *RentalRepo) addStockPlaces(ctx context.Context, tenant uuid.UUID, items []domain.StockListItem) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	index := make(map[uuid.UUID]*domain.StockListItem, len(items))
	for i := range items {
		ids[i], index[items[i].EquipmentID] = items[i].EquipmentID, &items[i]
	}
	rows, err := r.pool.Query(ctx, `SELECT l.equipment_id,l.location_id,COALESCE(p.code,''),p.warehouse_id,COALESCE(p.warehouse_name,''),l.quantity_available::bigint,l.quantity_blocked::bigint
		FROM equipment_location_stock l LEFT JOIN stock_places p ON p.tenant_id=l.tenant_id AND p.location_id=l.location_id
		WHERE l.tenant_id=$1 AND l.equipment_id=ANY($2) AND (l.quantity_available>0 OR l.quantity_blocked>0)
		ORDER BY p.warehouse_name NULLS LAST,p.code,l.location_id`, tenant, ids)
	if err != nil {
		return err
	}
	var equipment uuid.UUID
	var place domain.StockListPlace
	if _, err = pgx.ForEachRow(rows, []any{&equipment, &place.LocationID, &place.Code, &place.WarehouseID, &place.WarehouseName, &place.InStock, &place.Blocked}, func() error {
		item := index[equipment]
		item.Places = append(item.Places, place)
		item.Unassigned -= place.InStock
		place.WarehouseID = nil
		return nil
	}); err != nil {
		return err
	}
	rows, err = r.pool.Query(ctx, `SELECT m.equipment_id,m.warehouse_id,COALESCE((SELECT p.warehouse_name FROM stock_places p WHERE p.tenant_id=m.tenant_id AND p.warehouse_id=m.warehouse_id LIMIT 1),''),m.minimum_stock::bigint
		FROM equipment_warehouse_minimums m WHERE m.tenant_id=$1 AND m.equipment_id=ANY($2) ORDER BY 3,m.warehouse_id`, tenant, ids)
	if err != nil {
		return err
	}
	var minimum domain.StockWarehouseMinimum
	_, err = pgx.ForEachRow(rows, []any{&equipment, &minimum.WarehouseID, &minimum.WarehouseName, &minimum.MinimumStock}, func() error {
		item := index[equipment]
		minimum.InStock = 0
		for _, p := range item.Places {
			if p.WarehouseID != nil && *p.WarehouseID == minimum.WarehouseID {
				minimum.InStock += p.InStock
			}
		}
		item.Minimums = append(item.Minimums, minimum)
		return nil
	})
	return err
}

// SetWarehouseMinimum stores or, with 0, removes the minimum for one building.
func (r *RentalRepo) SetWarehouseMinimum(ctx context.Context, tenant, equipment, warehouse uuid.UUID, minimum int) error {
	if tenant == uuid.Nil {
		return apperrors.ErrUnauthorized
	}
	if equipment == uuid.Nil || warehouse == uuid.Nil || !validMeasure(&minimum) {
		return badCommand("Der Mindestbestand muss eine ganze Zahl ab 0 sein.")
	}
	var known bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2)`, tenant, equipment).Scan(&known); err != nil {
		return err
	}
	if !known {
		return apperrors.ErrNotFound
	}
	if minimum == 0 {
		_, err := r.pool.Exec(ctx, `DELETE FROM equipment_warehouse_minimums WHERE tenant_id=$1 AND equipment_id=$2 AND warehouse_id=$3`, tenant, equipment, warehouse)
		return err
	}
	if err := requireOwn(ctx, r.pool, tenant, equipment); err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `INSERT INTO equipment_warehouse_minimums(tenant_id,equipment_id,warehouse_id,minimum_stock)
		SELECT $1,$2,$3,$4 WHERE EXISTS(SELECT 1 FROM stock_places WHERE tenant_id=$1 AND warehouse_id=$3)
		ON CONFLICT(tenant_id,equipment_id,warehouse_id) DO UPDATE SET minimum_stock=EXCLUDED.minimum_stock`, tenant, equipment, warehouse, minimum)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflict("In diesem Lager gibt es noch keinen Lagerplatz. Bitte zuerst unter „Lagerorte“ einen Platz anlegen.")
	}
	return nil
}

// PlaceStock counts articles and pieces that still lie at the given places,
// whether or not the article itself is still active.
func (r *RentalRepo) PlaceStock(ctx context.Context, tenant uuid.UUID, places []uuid.UUID) (domain.PlaceStock, error) {
	var result domain.PlaceStock
	if tenant == uuid.Nil {
		return result, apperrors.ErrUnauthorized
	}
	err := r.pool.QueryRow(ctx, `SELECT COUNT(DISTINCT equipment_id),COALESCE(SUM(quantity_available+quantity_blocked),0)::bigint,
		(SELECT COALESCE(SUM(quantity_in_transit),0)::bigint FROM stock_transfer_lines WHERE tenant_id=$1 AND quantity_in_transit>0 AND line->>'to_location_id'=ANY(SELECT place::text FROM unnest($2::uuid[]) AS place))
		FROM equipment_location_stock WHERE tenant_id=$1 AND location_id=ANY($2) AND (quantity_available>0 OR quantity_blocked>0)`, tenant, places).Scan(&result.Articles, &result.Quantity, &result.Arriving)
	return result, err
}
