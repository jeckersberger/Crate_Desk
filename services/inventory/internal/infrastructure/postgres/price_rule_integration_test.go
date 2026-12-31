package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func (f *rentalFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

// Stellt den Stand vor 025 her, füllt ihn und wendet die Migration darauf an.
func TestPriceTiersMigrationKeepsOldRules(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	f.exec(t, `DROP TABLE price_settings`)
	f.exec(t, `ALTER TABLE price_rules DROP COLUMN tiers, DROP COLUMN quantity_tiers, DROP COLUMN season_adjust_bp, DROP COLUMN use_company_factors`)
	insert := func(columns, values string) uuid.UUID {
		id := uuid.New()
		f.exec(t, `INSERT INTO price_rules (id, tenant_id, equipment_id, base_price_day`+columns+`) VALUES ($1, $2, $3, 5000`+values+`)`, id, f.tenant, f.equipment)
		return id
	}
	plain := insert("", "")
	full := insert(", base_price_week, tier2_from_days, tier2_price_day, tier3_from_days, tier3_price_day, qty_discount_threshold, qty_discount_pct, season_start, season_end, season_surcharge_pct", ", 25000, 4, 4000, 8, 3000, 5, 10, '2026-06-01', '2026-09-30', 20")
	overlap := insert(", tier2_from_days, tier2_price_day, tier3_from_days, tier3_price_day", ", 8, 4000, 4, 3000")
	partial := insert(", tier2_from_days, tier3_from_days, tier3_price_day, qty_discount_pct, season_surcharge_pct", ", 3, 0, 3000, 10, 20")
	extreme := insert(", qty_discount_threshold, qty_discount_pct, tier2_from_days, tier2_price_day", ", 0, 250, -5, -1")
	empty := insert(", qty_discount_pct, season_surcharge_pct, is_active", ", NULL, NULL, NULL")

	migration, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "025_price_tiers.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 2; run++ {
		f.exec(t, string(migration))
	}
	repo := NewPriceRuleRepo(f.pool)
	day := func(from int, value int64) domain.DurationTier {
		return domain.DurationTier{FromDays: from, Kind: domain.TierDayPrice, Value: value}
	}
	for name, tc := range map[string]struct {
		id       uuid.UUID
		tiers    []domain.DurationTier
		quantity []domain.QuantityTier
		season   int64
	}{
		"nur Tagespreis":      {plain, nil, nil, 0},
		"alles":               {full, []domain.DurationTier{day(4, 4000), day(8, 3000)}, []domain.QuantityTier{{FromQuantity: 5, DiscountBP: 1000}}, 2000},
		"Staffel 3 vor 2":     {overlap, []domain.DurationTier{day(4, 3000)}, nil, 0},
		"unvollständig":       {partial, []domain.DurationTier{day(1, 3000)}, nil, 0},
		"außerhalb des Maßes": {extreme, []domain.DurationTier{day(1, 0)}, []domain.QuantityTier{{FromQuantity: 1, DiscountBP: 10_000}}, 0},
		"leere Felder":        {empty, nil, nil, 0},
	} {
		rule, err := repo.GetByID(ctx, tc.id, f.tenant)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, _ := json.Marshal([]any{rule.Tiers, rule.QuantityTiers, rule.SeasonAdjustBP})
		want, _ := json.Marshal([]any{append([]domain.DurationTier{}, tc.tiers...), append([]domain.QuantityTier{}, tc.quantity...), tc.season})
		if string(got) != string(want) || rule.BasePriceDay != 5000 || !rule.IsActive {
			t.Errorf("%s: %s, erwartet %s", name, got, want)
		}
		if err := rule.Validate(); err != nil {
			t.Errorf("%s lässt sich nicht mehr speichern: %v", name, err)
		}
	}
	basis, err := repo.LoadBasis(ctx, f.tenant, []uuid.UUID{f.equipment}, nil)
	if err != nil || basis.DeviceRules[f.equipment].ID != plain {
		t.Errorf("bei alten doppelten Regeln gilt die älteste: %+v %v", basis, err)
	}
}

func TestPriceRulesInDatabase(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	repo := NewPriceRuleRepo(f.pool)
	category, foreignCategory, foreignTenant := uuid.New(), uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO categories (id, tenant_id, name) VALUES ($1, $2, 'Ton'), ($3, $4, 'Fremd')`, category, f.tenant, foreignCategory, foreignTenant)

	week := int64(9000)
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	rule := &domain.PriceRule{ID: uuid.New(), TenantID: f.tenant, EquipmentID: &f.equipment, BasePriceDay: 1000, BasePriceWeek: &week, IsActive: true,
		Tiers:         []domain.DurationTier{{FromDays: 2, Kind: domain.TierFactor, Value: 15_000, ExtraPerDay: 500}},
		QuantityTiers: []domain.QuantityTier{{FromQuantity: 3, DiscountBP: 750}}, SeasonStart: &start, SeasonEnd: &start, SeasonAdjustBP: -500}
	if err := rule.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, rule); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.GetByID(ctx, rule.ID, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(rule)
	if got, _ := json.Marshal(stored); string(got) != string(want) || stored.TargetName != "Rental test" {
		t.Errorf("gespeichert %s\nerwartet    %s", got, want)
	}
	if _, err := repo.GetByID(ctx, rule.ID, foreignTenant); !errors.Is(err, domain.ErrPriceRuleNotFound) {
		t.Errorf("fremder Mandant liest: %v", err)
	}
	if err := repo.Delete(ctx, rule.ID, foreignTenant); !errors.Is(err, domain.ErrPriceRuleNotFound) {
		t.Errorf("fremder Mandant löscht: %v", err)
	}

	simple := func(tenant uuid.UUID, equipmentID, categoryID *uuid.UUID) *domain.PriceRule {
		created := &domain.PriceRule{ID: uuid.New(), TenantID: tenant, EquipmentID: equipmentID, CategoryID: categoryID, IsActive: true}
		if err := created.Validate(); err != nil {
			t.Fatal(err)
		}
		return created
	}
	for name, tc := range map[string]struct {
		rule *domain.PriceRule
		want error
	}{
		"fremde Kategorie":    {simple(f.tenant, nil, &foreignCategory), domain.ErrPriceTarget},
		"fremdes Gerät":       {simple(foreignTenant, &f.equipment, nil), domain.ErrPriceTarget},
		"zweite aktive Regel": {simple(f.tenant, &f.equipment, nil), domain.ErrPriceRuleExists},
		"freie Kategorie":     {simple(f.tenant, nil, &category), nil},
	} {
		if err := repo.Create(ctx, tc.rule); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	moved := *stored
	moved.EquipmentID, moved.CategoryID = nil, &foreignCategory
	if err := repo.Update(ctx, &moved); !errors.Is(err, domain.ErrPriceTarget) {
		t.Errorf("Regel auf fremde Kategorie verschoben: %v", err)
	}
	moved.CategoryID = &category
	if err := repo.Update(ctx, &moved); !errors.Is(err, domain.ErrPriceRuleExists) {
		t.Errorf("Regel auf belegte Kategorie verschoben: %v", err)
	}
	stored.IsActive = false
	if err := repo.Update(ctx, stored); err != nil {
		t.Fatal(err)
	}

	// Nach dem Abschalten darf genau eine neue Regel entstehen, auch gleichzeitig.
	var wait sync.WaitGroup
	results := make(chan error, 6)
	for range 6 {
		created := simple(f.tenant, &f.equipment, nil)
		wait.Go(func() { results <- repo.Create(ctx, created) })
	}
	wait.Wait()
	close(results)
	created := 0
	for err := range results {
		if err == nil {
			created++
		} else if !errors.Is(err, domain.ErrPriceRuleExists) {
			t.Error(err)
		}
	}
	if created != 1 {
		t.Errorf("%d aktive Regeln gleichzeitig angelegt", created)
	}

	for name, tc := range map[string]struct {
		tenant uuid.UUID
		filter domain.PriceRuleFilter
		want   int
	}{
		"alle":       {f.tenant, domain.PriceRuleFilter{Page: 1, PerPage: 2}, 3},
		"ein Gerät":  {f.tenant, domain.PriceRuleFilter{EquipmentID: &f.equipment, Page: 1, PerPage: 10}, 2},
		"Kategorie":  {f.tenant, domain.PriceRuleFilter{CategoryID: &category, Page: 1, PerPage: 10}, 1},
		"fremd":      {foreignTenant, domain.PriceRuleFilter{Page: 1, PerPage: 10}, 0},
		"weit außen": {f.tenant, domain.PriceRuleFilter{Page: 9, PerPage: 10}, 3},
	} {
		items, total, err := repo.List(ctx, tc.tenant, tc.filter)
		if err != nil || total != int64(tc.want) || items == nil || len(items) > tc.filter.PerPage {
			t.Errorf("%s: %d von %d, %v", name, len(items), total, err)
		}
	}
}

func TestPriceBasisIsTenantScoped(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	repo := NewPriceRuleRepo(f.pool)
	foreign, root, child, kind, foreignKind, bundle, hollow := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO categories (id, tenant_id, name, parent_id) VALUES ($1, $2, 'Ton', NULL), ($3, $2, 'Boxen', $1)`, root, f.tenant, child)
	f.exec(t, `UPDATE equipment SET category_id = $2, rental_price_day = 1000, rental_price_week = NULL WHERE id = $1`, f.equipment, child)
	f.exec(t, `INSERT INTO equipment_types (id, tenant_id, category_id, name, default_rental_price_day) VALUES ($1, $2, $3, 'Box', 2000), ($4, $5, NULL, 'Geheim', 9999)`, kind, f.tenant, child, foreignKind, foreign)
	f.exec(t, `INSERT INTO equipment_bundles (id, tenant_id, name) VALUES ($1, $2, 'PA'), ($3, $2, 'Leer')`, bundle, f.tenant, hollow)
	f.exec(t, `INSERT INTO equipment_bundle_items (bundle_id, equipment_type_id, quantity, is_optional) VALUES ($1, $2, 2, FALSE), ($1, $3, 1, TRUE)`, bundle, kind, foreignKind)
	rule := &domain.PriceRule{ID: uuid.New(), TenantID: f.tenant, CategoryID: &root, UseCompanyFactors: true, IsActive: true, Tiers: []domain.DurationTier{}, QuantityTiers: []domain.QuantityTier{}}
	if err := repo.Create(ctx, rule); err != nil {
		t.Fatal(err)
	}
	for _, value := range []int64{10_000, 25_000} { // zweites Speichern ersetzt
		if err := repo.SaveFactors(ctx, f.tenant, f.actor, []domain.DurationTier{{FromDays: 1, Kind: domain.TierFactor, Value: value}}); err != nil {
			t.Fatal(err)
		}
	}

	basis, err := repo.LoadBasis(ctx, f.tenant, []uuid.UUID{f.equipment}, []uuid.UUID{bundle, hollow})
	if err != nil {
		t.Fatal(err)
	}
	query := domain.PriceQuery{Start: time.Now(), Days: 1, Quantity: 1}
	if price, err := basis.EquipmentPrice(f.equipment, query); err != nil || price.UnitPrice != 2500 || price.AppliedRule != domain.PriceFromCategoryRule {
		t.Errorf("Gerät über Oberkategorie: %+v %v", price, err)
	}
	if price, err := basis.BundlePrice(bundle, query); err != nil || price.UnitPrice != 10000 {
		t.Errorf("Set: %+v %v", price, err)
	}
	if name := basis.Bundles[bundle].Parts[0].Item.Name + basis.Bundles[bundle].Parts[1].Item.Name; name != "BoxUnbekannter Gerätetyp" && name != "Unbekannter GerätetypBox" {
		t.Errorf("Gerätetyp eines anderen Mandanten sichtbar: %s", name)
	}
	if _, err := basis.BundlePrice(hollow, query); !errors.Is(err, domain.ErrNoPricingAvailable) {
		t.Errorf("leeres Set: %v", err)
	}

	f.exec(t, `UPDATE equipment SET kind='consumable', unit='Rolle', equipment_type_id=$2 WHERE id=$1`, f.equipment, kind)
	used, err := repo.LoadBasis(ctx, f.tenant, []uuid.UUID{f.equipment}, []uuid.UUID{bundle})
	if err != nil {
		t.Fatal(err)
	}
	types, err := repo.LoadTypes(ctx, f.tenant, []uuid.UUID{kind})
	if item := used.Equipment[f.equipment]; err != nil || !item.Consumable || item.Unit != "Rolle" || !types[kind].Item.Consumable || !used.Bundles[bundle].Main().Consumable {
		t.Errorf("Verbrauchsmaterial nicht erkannt: %+v %+v %v", item, types[kind].Item, err)
	}
	if basis.Equipment[f.equipment].Consumable || basis.Bundles[bundle].Main().Consumable {
		t.Error("Mietgerät als Verbrauchsmaterial erkannt")
	}

	other, err := repo.LoadBasis(ctx, foreign, []uuid.UUID{f.equipment}, []uuid.UUID{bundle})
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Equipment)+len(other.Bundles)+len(other.Factors)+len(other.CategoryRules)+len(other.Categories) != 0 {
		t.Errorf("fremder Mandant sieht %+v", other)
	}
}
