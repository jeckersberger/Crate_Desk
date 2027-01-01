package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ShopRepo reads and changes what the web shop offers.
type ShopRepo struct {
	pool        *pgxpool.Pool
	accessories *RentalRepo
}

func NewShopRepo(pool *pgxpool.Pool) *ShopRepo {
	return &ShopRepo{pool: pool, accessories: NewRentalRepo(pool)}
}

// rentable excludes archived and retired items and devices of partner companies.
const rentable = `COALESCE(e.is_active,FALSE) AND e.loan_id IS NULL AND e.status<>'retired' AND e.condition<>'decommissioned'`

// shopItems is everything that can be offered: items without a type, one entry
// for all rentable items of a type and sets with at least one fixed part. Items
// with a type are known, but not listed on their own.
const shopItems = `WITH shop_items AS (
	SELECT 'device'::text AS kind, e.id, e.name, e.shop_description AS description, COALESCE(e.category_id, t.category_id) AS category_id,
		e.shop_visible AND t.id IS NULL AS visible, t.id IS NULL AS listed,
		CASE WHEN t.id IS NULL THEN '{}'::uuid[] ELSE ARRAY[t.id] END AS photo_types
		FROM equipment e LEFT JOIN equipment_types t ON t.tenant_id=e.tenant_id AND t.id=e.equipment_type_id
		WHERE e.tenant_id=$1 AND ` + rentable + `
	UNION ALL
	SELECT 'type', t.id, t.name, t.shop_description, t.category_id, t.shop_visible, TRUE, ARRAY[t.id] FROM equipment_types t WHERE t.tenant_id=$1
		AND EXISTS (SELECT 1 FROM equipment e WHERE e.tenant_id=$1 AND e.equipment_type_id=t.id AND ` + rentable + `)
	UNION ALL
	SELECT 'set', b.id, b.name, b.shop_description, b.category_id, b.shop_visible, TRUE,
		ARRAY(SELECT i.equipment_type_id FROM equipment_bundle_items i WHERE i.bundle_id=b.id AND NOT COALESCE(i.is_optional,FALSE) AND i.quantity>0 ORDER BY i.sort_order, i.id)
		FROM equipment_bundles b WHERE b.tenant_id=$1 AND COALESCE(b.is_active,FALSE)
		AND EXISTS (SELECT 1 FROM equipment_bundle_items i WHERE i.bundle_id=b.id AND NOT COALESCE(i.is_optional,FALSE) AND i.quantity>0)
) `

// Items lists one page of the offer.
func (r *ShopRepo) Items(ctx context.Context, tenant uuid.UUID, f domain.ShopFilter) ([]domain.ShopStaffItem, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	const where = ` FROM shop_items s LEFT JOIN categories c ON c.tenant_id=$1 AND c.id=s.category_id
		WHERE s.listed AND ($2::boolean IS NULL OR s.visible=$2) AND ($3='' OR s.kind=$3)
		AND ($4='' OR s.name ILIKE $4 OR s.description ILIKE $4 OR c.name ILIKE $4)
		AND ($5::uuid IS NULL OR s.category_id IN (
			WITH RECURSIVE below(id) AS (SELECT id FROM categories WHERE tenant_id=$1 AND id=$5
				UNION SELECT k.id FROM categories k JOIN below ON k.parent_id=below.id WHERE k.tenant_id=$1) SELECT id FROM below))`
	search := ""
	if f.Search != "" {
		search = "%" + likeEscape.Replace(f.Search) + "%"
	}
	args := []any{tenant, f.Visible, f.Kind, search, f.Category}
	var total int64
	if err := r.pool.QueryRow(ctx, shopItems+`SELECT COUNT(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("shop_repo: count: %w", err)
	}
	rows, err := r.pool.Query(ctx, shopItems+`SELECT s.kind,s.id,s.name,s.description,c.id,COALESCE(c.name,''),s.visible,s.photo_types`+where+` ORDER BY LOWER(s.name), s.id LIMIT $6 OFFSET $7`,
		append(args, f.PerPage, (f.Page-1)*f.PerPage)...)
	if err != nil {
		return nil, 0, fmt.Errorf("shop_repo: list: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (i domain.ShopStaffItem, err error) {
		err = row.Scan(&i.Kind, &i.ID, &i.Name, &i.Description, &i.CategoryID, &i.Category, &i.Visible, &i.PhotoTypes)
		return
	})
	if err != nil {
		return nil, 0, fmt.Errorf("shop_repo: list: %w", err)
	}
	return items, total, nil
}

var likeEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Categories lists the categories of the public offer together with their parents.
func (r *ShopRepo) Categories(ctx context.Context, tenant uuid.UUID) ([]domain.ShopCategory, error) {
	rows, err := r.pool.Query(ctx, strings.Replace(shopItems, "WITH ", "WITH RECURSIVE ", 1)+`, used(id) AS (
		SELECT category_id FROM shop_items WHERE visible AND category_id IS NOT NULL
		UNION SELECT c.parent_id FROM categories c JOIN used ON used.id=c.id WHERE c.tenant_id=$1 AND c.parent_id IS NOT NULL)
		SELECT id, name, parent_id FROM categories WHERE tenant_id=$1 AND id IN (SELECT id FROM used) ORDER BY LOWER(name), id`, tenant)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: categories: %w", err)
	}
	categories, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c domain.ShopCategory, err error) {
		err = row.Scan(&c.ID, &c.Name, &c.ParentID)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("shop_repo: categories: %w", err)
	}
	return categories, nil
}

// Needs reads what the positions consist of. Unknown and foreign references are
// left out; with public also everything that is not switched on.
func (r *ShopRepo) Needs(ctx context.Context, tenant uuid.UUID, refs []domain.ShopRef, public bool) (map[domain.ShopRef]domain.ShopNeed, error) {
	ids := make([]uuid.UUID, len(refs))
	for i, ref := range refs {
		ids[i] = ref.ID
	}
	needs := map[domain.ShopRef]domain.ShopNeed{}
	rows, err := r.pool.Query(ctx, shopItems+`SELECT s.kind,s.id,s.name,s.description,s.category_id,COALESCE(e.unit,'Set'),s.photo_types
		FROM shop_items s LEFT JOIN equipment e ON s.kind='device' AND e.tenant_id=$1 AND e.id=s.id WHERE s.id=ANY($2) AND (s.visible OR NOT $3)`, tenant, ids, public)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: needs: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (n domain.ShopNeed, err error) {
		err = row.Scan(&n.Item.Kind, &n.Item.ID, &n.Item.Name, &n.Item.Description, &n.Item.CategoryID, &n.Unit, &n.Item.PhotoTypes)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("shop_repo: needs: %w", err)
	}
	for _, need := range items {
		switch need.Item.Kind {
		case domain.ShopDevice:
			need.Parts = []domain.ShopPart{{EquipmentID: need.Item.ID, Name: need.Item.Name, Unit: need.Unit, PerPiece: 1}}
		case domain.ShopType:
			main := domain.ShopTypePart{TypeID: need.Item.ID, Main: true, Name: need.Item.Name, PerPiece: 1}
			if main.Candidates, err = typeItems(ctx, r.pool, tenant, need.Item.ID); err != nil {
				return nil, err
			}
			need.Types, need.Unit = []domain.ShopTypePart{main}, "Stück"
		default:
			if need.Types, err = setParts(ctx, r.pool, tenant, need.Item.ID); err != nil {
				return nil, err
			}
		}
		accessories, err := r.articleAccessories(ctx, tenant, need)
		if err != nil {
			return nil, err
		}
		for _, a := range accessories {
			if a.Required {
				need.Parts = append(need.Parts, domain.ShopPart{EquipmentID: a.EquipmentID, Name: a.Name, Unit: a.Unit, PerPiece: a.Quantity, Included: true})
			}
		}
		needs[need.Item.ShopRef] = need
	}
	return needs, nil
}

func typeItems(ctx context.Context, db database.DBTX, tenant, kind uuid.UUID) ([]domain.ShopPart, error) {
	rows, err := db.Query(ctx, `SELECT e.id, e.name, e.unit FROM equipment e WHERE e.tenant_id=$1 AND e.equipment_type_id=$2 AND `+rentable+` ORDER BY e.name, e.id`, tenant, kind)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: type: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p domain.ShopPart, err error) {
		err = row.Scan(&p.EquipmentID, &p.Name, &p.Unit)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("shop_repo: type: %w", err)
	}
	return items, nil
}

// articleAccessories reads the accessories of an item. For a type only those
// count that every piece has in the same way; a set brings its own parts.
func (r *ShopRepo) articleAccessories(ctx context.Context, tenant uuid.UUID, need domain.ShopNeed) ([]domain.Accessory, error) {
	if need.Item.Kind == domain.ShopDevice {
		return r.accessories.OfferedAccessories(ctx, tenant, need.Item.ID)
	}
	if need.Item.Kind != domain.ShopType || len(need.Types[0].Candidates) == 0 {
		return nil, nil
	}
	pieces := []uuid.UUID{}
	for _, candidate := range need.Types[0].Candidates {
		pieces = append(pieces, candidate.EquipmentID)
	}
	rows, err := r.pool.Query(ctx, `SELECT accessory_id, COUNT(*)=$3 FROM equipment_accessories WHERE tenant_id=$1 AND equipment_id=ANY($2)
		GROUP BY accessory_id, quantity, required`, tenant, pieces, len(pieces))
	if err != nil {
		return nil, fmt.Errorf("shop_repo: accessories: %w", err)
	}
	shared, all := map[uuid.UUID]bool{}, true
	var id uuid.UUID
	var everywhere bool
	if _, err = pgx.ForEachRow(rows, []any{&id, &everywhere}, func() error {
		all = all && everywhere
		if everywhere {
			shared[id] = true
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("shop_repo: accessories: %w", err)
	}
	if len(shared) == 0 {
		return nil, nil
	}
	offered, err := r.accessories.OfferedAccessories(ctx, tenant, pieces[0])
	if err != nil || all {
		return offered, err
	}
	return slices.DeleteFunc(offered, func(a domain.Accessory) bool { return !shared[a.EquipmentID] }), nil
}

func setParts(ctx context.Context, db database.DBTX, tenant, bundle uuid.UUID) ([]domain.ShopTypePart, error) {
	rows, err := db.Query(ctx, `SELECT i.equipment_type_id, COALESCE(t.name,'Unbekannter Gerätetyp'), i.quantity, e.id, COALESCE(e.name,''), COALESCE(e.unit,'')
		FROM (SELECT equipment_type_id, SUM(quantity)::int AS quantity, MIN(sort_order) AS position FROM equipment_bundle_items
			WHERE bundle_id=$2 AND NOT COALESCE(is_optional,FALSE) AND quantity>0 GROUP BY equipment_type_id) i
		LEFT JOIN equipment_types t ON t.tenant_id=$1 AND t.id=i.equipment_type_id
		LEFT JOIN equipment e ON e.tenant_id=$1 AND e.equipment_type_id=t.id AND `+rentable+`
		ORDER BY i.position, i.equipment_type_id, e.name, e.id`, tenant, bundle)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: set: %w", err)
	}
	parts, last := []domain.ShopTypePart{}, uuid.Nil
	_, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var kind uuid.UUID
		var part domain.ShopTypePart
		var id *uuid.UUID
		var candidate domain.ShopPart
		if err := row.Scan(&kind, &part.Name, &part.PerPiece, &id, &candidate.Name, &candidate.Unit); err != nil {
			return struct{}{}, err
		}
		if kind != last {
			part.TypeID = kind
			parts, last = append(parts, part), kind
		}
		if id != nil {
			candidate.EquipmentID = *id
			parts[len(parts)-1].Candidates = append(parts[len(parts)-1].Candidates, candidate)
		}
		return struct{}{}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("shop_repo: set: %w", err)
	}
	return parts, nil
}

// Suggestions are the optional accessories that are in the shop themselves.
func (r *ShopRepo) Suggestions(ctx context.Context, tenant uuid.UUID, article domain.ShopRef) ([]domain.ShopSuggestion, error) {
	result := []domain.ShopSuggestion{}
	needs, err := r.Needs(ctx, tenant, []domain.ShopRef{article}, true)
	if err != nil {
		return nil, err
	}
	need, ok := needs[article]
	if !ok {
		return result, nil
	}
	offered, err := r.articleAccessories(ctx, tenant, need)
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, a := range offered {
		if !a.Required {
			ids = append(ids, a.EquipmentID)
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	// An accessory with a type is offered as this type, like everywhere in the shop.
	articles, refs := map[uuid.UUID]domain.ShopRef{}, []domain.ShopRef{}
	rows, err := r.pool.Query(ctx, `SELECT e.id, CASE WHEN t.id IS NULL THEN 'device' ELSE 'type' END, COALESCE(t.id,e.id)
		FROM equipment e LEFT JOIN equipment_types t ON t.tenant_id=e.tenant_id AND t.id=e.equipment_type_id WHERE e.tenant_id=$1 AND e.id=ANY($2)`, tenant, ids)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: suggestions: %w", err)
	}
	var id uuid.UUID
	var ref domain.ShopRef
	if _, err = pgx.ForEachRow(rows, []any{&id, &ref.Kind, &ref.ID}, func() error {
		if ref != article {
			articles[id], refs = ref, append(refs, ref)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("shop_repo: suggestions: %w", err)
	}
	visible, err := r.Needs(ctx, tenant, refs, true)
	if err != nil {
		return nil, err
	}
	for _, a := range offered {
		ref := articles[a.EquipmentID]
		if need, ok := visible[ref]; ok && !a.Required {
			delete(visible, ref) // several accessories may be of one type
			result = append(result, domain.ShopSuggestion{ShopItem: need.Item, Quantity: min(a.Quantity, domain.ShopMaxQuantity)})
		}
	}
	return result, nil
}

// Free reads how much of each item is free over the whole period. An item stays
// with one job for the period, so its lowest free quantity counts. Among
// interchangeable items reading stops as soon as enough are found.
func (r *ShopRepo) Free(ctx context.Context, tenant uuid.UUID, demands []domain.ShopDemand, from, to time.Time) (map[uuid.UUID]int64, error) {
	free := map[uuid.UUID]int64{}
	if !validAvailabilityWindow(from, to) {
		return nil, badCommand("Bitte einen gültigen Zeitraum von höchstens 366 Tagen wählen.")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var now time.Time
	if err = tx.QueryRow(ctx, `SELECT transaction_timestamp()`).Scan(&now); err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, demand := range demands {
		ids = append(ids, demand.Items...)
	}
	facts, err := loadStockFacts(ctx, tx, tenant, ids, now, false)
	if err != nil {
		return nil, err
	}
	for _, demand := range demands {
		var found int64
		for _, id := range demand.Items {
			if found >= demand.Needed {
				break
			}
			if _, known := free[id]; !known {
				detail, err := facts.availability(id, from, to, now)
				if err != nil {
					return nil, err
				}
				free[id] = detail.Available
			}
			found += max(free[id], 0)
		}
	}
	return free, tx.Commit(ctx)
}

// Change switches items on or off or saves the text of one; all or nothing.
func (r *ShopRepo) Change(ctx context.Context, tenant, actor uuid.UUID, change domain.ShopChange) error {
	wanted := map[string]map[uuid.UUID]bool{domain.ShopDevice: {}, domain.ShopType: {}, domain.ShopSet: {}}
	for _, ref := range change.Items {
		wanted[ref.Kind][ref.ID] = true
	}
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		changed, err := changeShop(ctx, tx, "equipment", tenant, wanted[domain.ShopDevice], change)
		if err != nil {
			return err
		}
		for _, id := range changed {
			if err := equipmentAudit(ctx, tx, tenant, actor, id, "inventory.shop", map[string]any{"visible": change.Visible, "description": change.Description}); err != nil {
				return err
			}
		}
		if _, err = changeShop(ctx, tx, "equipment_types", tenant, wanted[domain.ShopType], change); err != nil {
			return err
		}
		_, err = changeShop(ctx, tx, "equipment_bundles", tenant, wanted[domain.ShopSet], change)
		return err
	})
}

func changeShop(ctx context.Context, tx pgx.Tx, table string, tenant uuid.UUID, wanted map[uuid.UUID]bool, change domain.ShopChange) ([]uuid.UUID, error) {
	if len(wanted) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(wanted))
	for id := range wanted {
		ids = append(ids, id)
	}
	// Always in the same order, so two changes at once cannot block each other.
	rows, err := tx.Query(ctx, `SELECT id FROM `+table+` WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id FOR UPDATE`, tenant, ids)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: change: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("shop_repo: change: %w", err)
	}
	if len(found) != len(wanted) {
		return nil, apperrors.ErrNotFound
	}
	rows, err = tx.Query(ctx, `UPDATE `+table+` SET shop_visible=COALESCE($3,shop_visible), shop_description=COALESCE($4,shop_description), updated_at=NOW()
		WHERE tenant_id=$1 AND id=ANY($2) AND (shop_visible,shop_description) IS DISTINCT FROM (COALESCE($3,shop_visible),COALESCE($4,shop_description)) RETURNING id`,
		tenant, ids, change.Visible, change.Description)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: change: %w", err)
	}
	changed, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("shop_repo: change: %w", err)
	}
	return changed, nil
}
