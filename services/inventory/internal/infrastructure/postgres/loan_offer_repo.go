package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// sharedItems applies the rules of one partner: released devices appear under
// their type, unless the single device itself was released. Sets have to be
// released themselves. Excluded devices are never used, not even in a set.
const sharedItems = `WITH RECURSIVE
	open_categories(id) AS (SELECT id FROM categories WHERE tenant_id=$1 AND id=ANY($2)
		UNION SELECT c.id FROM categories c JOIN open_categories o ON c.parent_id=o.id WHERE c.tenant_id=$1),
	closed_categories(id) AS (SELECT id FROM categories WHERE tenant_id=$1 AND id=ANY($3)
		UNION SELECT c.id FROM categories c JOIN closed_categories o ON c.parent_id=o.id WHERE c.tenant_id=$1),
	allowed AS (SELECT e.id, e.name, t.id AS type_id, t.name AS type_name, e.id=ANY($6) AS single,
			COALESCE(e.category_id,t.category_id) IN (SELECT id FROM open_categories) OR t.id=ANY($4) OR e.id=ANY($6) AS released
		FROM equipment e LEFT JOIN equipment_types t ON t.tenant_id=e.tenant_id AND t.id=e.equipment_type_id
		WHERE e.tenant_id=$1 AND e.kind='device' AND ` + rentable + `
			AND COALESCE(COALESCE(e.category_id,t.category_id) NOT IN (SELECT id FROM closed_categories),TRUE)
			AND COALESCE(t.id<>ALL($5),TRUE) AND e.id<>ALL($7)),
	shared AS (
		SELECT 'type'::text AS kind, type_id AS id, type_name AS name, NULL::text AS words, array_agg(id) AS devices FROM allowed WHERE released AND NOT single AND type_id IS NOT NULL GROUP BY type_id, type_name
		UNION ALL SELECT 'device', id, name, type_name, ARRAY[id] FROM allowed WHERE released AND (single OR type_id IS NULL)
		UNION ALL SELECT 'set', b.id, b.name, NULL, NULL FROM equipment_bundles b WHERE b.tenant_id=$1 AND COALESCE(b.is_active,FALSE) AND b.id=ANY($8) AND b.id<>ALL($9)
			AND EXISTS (SELECT 1 FROM equipment_bundle_items i WHERE i.bundle_id=b.id AND NOT COALESCE(i.is_optional,FALSE) AND i.quantity>0))
`

func shareArgs(tenant uuid.UUID, s domain.LoanShares) []any {
	return []any{tenant, s.IDs(domain.ShareCategory, false), s.IDs(domain.ShareCategory, true), s.IDs(domain.ShopType, false), s.IDs(domain.ShopType, true),
		s.IDs(domain.ShopDevice, false), s.IDs(domain.ShopDevice, true), s.IDs(domain.ShopSet, false), s.IDs(domain.ShopSet, true)}
}

// SharedRefs lists one page of what the rules release. Every word of the search
// has to appear in the name.
func (r *LoanRepo) SharedRefs(ctx context.Context, tenant uuid.UUID, shares domain.LoanShares, search string, limit, offset int) ([]domain.ShopRef, int64, error) {
	words := []string{}
	for _, word := range strings.Fields(search) {
		words = append(words, "%"+likeEscape.Replace(word)+"%")
	}
	args := append(shareArgs(tenant, shares), words)
	const where = ` FROM shared WHERE NOT EXISTS (SELECT 1 FROM unnest($10::text[]) word WHERE NOT concat_ws(' ',name,words) ILIKE word)`
	var total int64
	if err := r.pool.QueryRow(ctx, sharedItems+`SELECT COUNT(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("loan_repo: shared: %w", err)
	}
	rows, err := r.pool.Query(ctx, sharedItems+`SELECT kind,id`+where+` ORDER BY LOWER(name),id LIMIT $11 OFFSET $12`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("loan_repo: shared: %w", err)
	}
	refs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ref domain.ShopRef, err error) {
		err = row.Scan(&ref.Kind, &ref.ID)
		return
	})
	if err != nil {
		return nil, 0, fmt.Errorf("loan_repo: shared: %w", err)
	}
	return refs, total, nil
}

// SharedStore answers like the store of the shop, but only knows what the rules
// release. Everything else does not exist for the partner.
type SharedStore struct {
	*ShopRepo
	shares domain.LoanShares
}

func (r *LoanRepo) SharedStore(shares domain.LoanShares) *SharedStore {
	return &SharedStore{ShopRepo: r.shop, shares: shares}
}

// Needs leaves out what is not released, also among interchangeable devices, and
// consumables, which do not come back.
func (s *SharedStore) Needs(ctx context.Context, tenant uuid.UUID, refs []domain.ShopRef, _ bool) (map[domain.ShopRef]domain.ShopNeed, error) {
	all, err := s.ShopRepo.Needs(ctx, tenant, refs, false)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, sharedItems+`SELECT kind,id,devices FROM shared`, shareArgs(tenant, s.shares)...)
	if err != nil {
		return nil, fmt.Errorf("loan_repo: shared needs: %w", err)
	}
	shared := map[domain.ShopRef]map[uuid.UUID]bool{}
	var ref domain.ShopRef
	var devices []uuid.UUID
	if _, err = pgx.ForEachRow(rows, []any{&ref.Kind, &ref.ID, &devices}, func() error {
		shared[ref] = asSet(devices)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("loan_repo: shared needs: %w", err)
	}
	rows, err = s.pool.Query(ctx, sharedItems+`SELECT id FROM allowed`, shareArgs(tenant, s.shares)...)
	if err != nil {
		return nil, fmt.Errorf("loan_repo: allowed: %w", err)
	}
	usable, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("loan_repo: allowed: %w", err)
	}
	parts := []uuid.UUID{}
	for _, need := range all {
		for _, part := range need.Parts {
			parts = append(parts, part.EquipmentID)
		}
	}
	rows, err = s.pool.Query(ctx, `SELECT id FROM equipment WHERE tenant_id=$1 AND id=ANY($2) AND kind='consumable'`, tenant, parts)
	if err != nil {
		return nil, fmt.Errorf("loan_repo: consumables: %w", err)
	}
	used, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("loan_repo: consumables: %w", err)
	}
	allowed, consumable, result := asSet(usable), asSet(used), map[domain.ShopRef]domain.ShopNeed{}
	for ref, need := range all {
		devices, ok := shared[ref]
		if !ok {
			continue
		}
		if ref.Kind == domain.ShopSet {
			devices = allowed
		}
		need.Parts = slices.DeleteFunc(need.Parts, func(part domain.ShopPart) bool { return consumable[part.EquipmentID] })
		for i, kind := range need.Types {
			candidates := []domain.ShopPart{}
			for _, candidate := range kind.Candidates {
				if devices[candidate.EquipmentID] {
					candidates = append(candidates, candidate)
				}
			}
			need.Types[i].Candidates = candidates
		}
		result[ref] = need
	}
	return result, nil
}

func asSet(ids []uuid.UUID) map[uuid.UUID]bool {
	set := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}
