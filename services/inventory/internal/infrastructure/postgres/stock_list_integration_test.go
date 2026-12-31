package postgres

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type stockListFixture struct {
	*rentalFixture
	main, north          uuid.UUID
	shelfA, shelfB, yard uuid.UUID
}

func (f *stockListFixture) add(t *testing.T, tenant uuid.UUID, name, kind string, total, available, minimum int, places map[uuid.UUID]int) uuid.UUID {
	t.Helper()
	id, ctx := uuid.New(), context.Background()
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,sku,status,condition,quantity_total,quantity_available,quantity_blocked,is_active,kind,minimum_stock,purchase_price) VALUES($1,$2,$3,$4,'available','operational',$5,$6,0,true,$7,$8,4711)`, id, tenant, name, "NR-"+name, total, available, kind, minimum); err != nil {
		t.Fatal(err)
	}
	for place, quantity := range places {
		if _, err := f.pool.Exec(ctx, `INSERT INTO equipment_location_stock(tenant_id,equipment_id,location_id,quantity_available) VALUES($1,$2,$3,$4)`, tenant, id, place, quantity); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func stockListTest(t *testing.T) *stockListFixture {
	t.Helper()
	f := &stockListFixture{rentalFixture: rentalTest(t, 1), main: uuid.New(), north: uuid.New(), shelfA: uuid.New(), shelfB: uuid.New(), yard: uuid.New()}
	if _, err := f.pool.Exec(context.Background(), `DELETE FROM equipment`); err != nil {
		t.Fatal(err)
	}
	places := []domain.StockPlace{
		{LocationID: f.shelfA, Code: "A-01", WarehouseID: &f.main, WarehouseName: "Hauptlager", IsActive: true},
		{LocationID: f.shelfB, Code: "B-01", WarehouseID: &f.main, WarehouseName: "Hauptlager", IsActive: true},
		{LocationID: f.yard, Code: "N-01", WarehouseID: &f.north, WarehouseName: "Außenlager Nord", IsActive: true},
	}
	if err := f.repo.SyncPlaces(context.Background(), f.tenant, places); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *stockListFixture) names(t *testing.T, filter domain.StockListFilter) []string {
	t.Helper()
	if filter.Sort == "" {
		filter.Sort = "name"
	}
	if filter.Page == 0 {
		filter.Page, filter.PerPage = 1, 25
	}
	items, total, err := f.repo.ListStock(context.Background(), f.tenant, filter)
	if err != nil {
		t.Fatal(err)
	}
	if filter.PerPage >= 25 && total != int64(len(items)) {
		t.Fatalf("total %d for %d rows", total, len(items))
	}
	names := []string{}
	for _, item := range items {
		names = append(names, item.Name)
	}
	return names
}

func TestStockListFiltersSortsAndPages(t *testing.T) {
	f := stockListTest(t)
	ctx := context.Background()
	f.add(t, f.tenant, "Lampe", domain.KindDevice, 8, 8, 0, map[uuid.UUID]int{f.shelfA: 5, f.yard: 3})
	f.add(t, f.tenant, "Kabel 100%", domain.KindDevice, 4, 4, 5, map[uuid.UUID]int{f.shelfB: 2})
	tape := f.add(t, f.tenant, "Band", domain.KindConsumable, 0, 0, 10, nil)
	f.add(t, f.tenant, "Verstärker", domain.KindDevice, 2, 0, 0, nil)
	f.add(t, uuid.New(), "Fremd", domain.KindDevice, 9, 9, 99, map[uuid.UUID]int{f.shelfA: 9})

	for name, tc := range map[string]struct {
		filter domain.StockListFilter
		want   []string
	}{
		"all by name":     {domain.StockListFilter{}, []string{"Band", "Kabel 100%", "Lampe", "Verstärker"}},
		"stock falling":   {domain.StockListFilter{Sort: "in_stock", Descending: true}, []string{"Lampe", "Kabel 100%", "Band", "Verstärker"}},
		"worst first":     {domain.StockListFilter{Sort: "status"}, []string{"Band", "Kabel 100%", "Verstärker", "Lampe"}},
		"literal percent": {domain.StockListFilter{Search: "0%"}, []string{"Kabel 100%"}},
		"by number":       {domain.StockListFilter{Search: "nr-lam"}, []string{"Lampe"}},
		"below minimum":   {domain.StockListFilter{Low: true}, []string{"Band", "Kabel 100%"}},
		"consumables":     {domain.StockListFilter{Kind: domain.KindConsumable}, []string{"Band"}},
		"main warehouse":  {domain.StockListFilter{WarehouseID: &f.main}, []string{"Kabel 100%", "Lampe"}},
		"outdoor":         {domain.StockListFilter{WarehouseID: &f.north}, []string{"Lampe"}},
		"one place":       {domain.StockListFilter{LocationID: &f.shelfB}, []string{"Kabel 100%"}},
		"second page":     {domain.StockListFilter{Page: 2, PerPage: 3}, []string{"Verstärker"}},
	} {
		if got := f.names(t, tc.filter); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v", name, got)
		}
	}

	items, _, err := f.repo.ListStock(ctx, f.tenant, domain.StockListFilter{WarehouseID: &f.north, Sort: "name", Page: 1, PerPage: 25})
	if err != nil {
		t.Fatal(err)
	}
	lamp := items[0]
	if lamp.InStock != 8 || lamp.InSelection == nil || *lamp.InSelection != 3 || lamp.Unassigned != 0 || len(lamp.Places) != 2 || lamp.Places[0].WarehouseName != "Außenlager Nord" || lamp.Places[1].Code != "A-01" || lamp.Status != domain.StockOK {
		t.Fatalf("%+v", lamp)
	}
	status := map[string]string{}
	all, _, _ := f.repo.ListStock(ctx, f.tenant, domain.StockListFilter{Sort: "name", Page: 1, PerPage: 25})
	for _, item := range all {
		status[item.Name] = item.Status
	}
	if status["Band"] != domain.StockEmpty || status["Kabel 100%"] != domain.StockLow || status["Verstärker"] != domain.StockOut {
		t.Fatalf("%v", status)
	}

	// A minimum for one building counts on its own.
	if err := f.repo.SetWarehouseMinimum(ctx, f.tenant, lamp.EquipmentID, f.north, 4); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.SetWarehouseMinimum(ctx, f.tenant, tape, f.north, 2); err != nil {
		t.Fatal(err)
	}
	if got := f.names(t, domain.StockListFilter{Low: true}); !reflect.DeepEqual(got, []string{"Band", "Kabel 100%", "Lampe"}) {
		t.Fatalf("warehouse minimum: %v", got)
	}
	if got := f.names(t, domain.StockListFilter{WarehouseID: &f.north}); !reflect.DeepEqual(got, []string{"Band", "Lampe"}) {
		t.Fatalf("used up article disappeared from its building: %v", got)
	}
	items, _, _ = f.repo.ListStock(ctx, f.tenant, domain.StockListFilter{Search: "Lampe", Sort: "name", Page: 1, PerPage: 25})
	if m := items[0].Minimums; len(m) != 1 || m[0].MinimumStock != 4 || m[0].InStock != 3 || m[0].WarehouseName != "Außenlager Nord" || items[0].Status != domain.StockLow {
		t.Fatalf("%+v", items[0])
	}
	if err := f.repo.SetWarehouseMinimum(ctx, f.tenant, lamp.EquipmentID, f.north, 0); err != nil {
		t.Fatal(err)
	}
	if got := f.names(t, domain.StockListFilter{Low: true, Kind: domain.KindDevice}); !reflect.DeepEqual(got, []string{"Kabel 100%"}) {
		t.Fatalf("removed minimum: %v", got)
	}
	if err := f.repo.SetWarehouseMinimum(ctx, uuid.New(), lamp.EquipmentID, f.north, 4); err == nil {
		t.Fatal("foreign company may set a minimum")
	}
	requireConflict(t, f.repo.SetWarehouseMinimum(ctx, f.tenant, lamp.EquipmentID, uuid.New(), 4))
	if _, _, err := f.repo.ListStock(ctx, f.tenant, domain.StockListFilter{Sort: "purchase_price", Page: 1, PerPage: 25}); err == nil {
		t.Fatal("unknown sort accepted")
	}
}

func TestPlaceStockAndSync(t *testing.T) {
	f := stockListTest(t)
	ctx := context.Background()
	id := f.add(t, f.tenant, "Lampe", domain.KindDevice, 5, 5, 0, map[uuid.UUID]int{f.shelfA: 5})
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET is_active=false WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if s, err := f.repo.PlaceStock(ctx, f.tenant, []uuid.UUID{f.shelfA, f.yard}); err != nil || s.Articles != 1 || s.Quantity != 5 || s.Arriving != 0 {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := f.repo.PlaceStock(ctx, uuid.New(), []uuid.UUID{f.shelfA}); err != nil || s.Articles != 0 {
		t.Fatalf("foreign: %+v %v", s, err)
	}
	if err := f.repo.SyncPlaces(ctx, f.tenant, []domain.StockPlace{{LocationID: f.shelfA, Code: "A-99", WarehouseID: &f.north, WarehouseName: "Außenlager Nord"}}); err != nil {
		t.Fatal(err)
	}
	var code string
	var known int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT code FROM stock_places WHERE location_id=$1),(SELECT COUNT(*) FROM stock_places)`, f.shelfA).Scan(&code, &known); err != nil || code != "A-99" || known != 3 {
		t.Fatalf("%s %d %v", code, known, err)
	}
	if err := f.repo.SyncPlaces(ctx, f.tenant, []domain.StockPlace{}); err != nil {
		t.Fatal(err)
	}
}

func TestStockMovementsShowConsumptionWithProject(t *testing.T) {
	f := consumableTest(t, 10)
	ctx := context.Background()
	warehouse, place := uuid.New(), uuid.New()
	if err := f.repo.SyncPlaces(ctx, f.tenant, []domain.StockPlace{{LocationID: place, Code: "A-01", WarehouseID: &warehouse, WarehouseName: "Hauptlager", IsActive: true}}); err != nil {
		t.Fatal(err)
	}
	revision := f.balancedStock(t).StockRevision
	move := rental.LocationCommand{OperationID: uuid.New(), Action: rental.MoveStock, ExpectedRevision: &revision, ToLocationID: &place, Quantity: 10, StockClass: "available", Reason: "Einräumen"}
	if _, err := f.repo.ExecuteLocation(ctx, f.tenant, f.actor, f.equipment, move, allowLocation); err != nil {
		t.Fatal(err)
	}
	f.must(t, f.command(rental.Allocate, 4))
	issue := f.command(rental.Checkout, 4)
	issue.LocationID = &place
	f.must(t, issue)
	receive := rental.WarehouseCommand{OperationID: uuid.New(), Action: rental.ReceiveStock, ExpectedRevision: f.balancedStock(t).StockRevision, LocationID: &place, Quantity: 5, Condition: "operational", Reason: "Lieferung", Reference: "LS-1"}
	if _, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, receive, allowLocation); err != nil {
		t.Fatal(err)
	}
	movements, total, err := f.repo.StockMovements(ctx, f.tenant, f.equipment, 1, 25)
	if err != nil || total != 3 || len(movements) != 3 {
		t.Fatalf("%d %v %+v", total, err, movements)
	}
	line := func(m domain.StockMovement) string {
		return fmt.Sprint(m.Action, *m.Quantity, m.FromPlace, ">", m.ToPlace, m.Reason, m.Reference, *m.TotalBefore, *m.TotalAfter, m.ProjectID != nil && *m.ProjectID == f.project)
	}
	want := []string{
		fmt.Sprint("receive_stock", 5, "", ">", "Hauptlager A-01", "Lieferung", "LS-1", 6, 11, false),
		fmt.Sprint("checkout", 4, "Hauptlager A-01", ">", "", "Verbrauch für Projekt", "", 10, 6, true),
		fmt.Sprint("move_stock", 10, "", ">", "Hauptlager A-01", "Einräumen", "", 10, 10, false),
	}
	for i := range want {
		if got := line(movements[i]); got != want[i] {
			t.Errorf("%d: %s, want %s", i, got, want[i])
		}
	}
	if _, _, err := f.repo.StockMovements(ctx, uuid.New(), f.equipment, 1, 25); err == nil {
		t.Fatal("foreign history readable")
	}
}
