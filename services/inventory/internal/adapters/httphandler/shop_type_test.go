package httphandler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
)

type shopLine = map[string]any

func (h *shopHarness) kind(name string, price int64, visible bool) uuid.UUID {
	h.t.Helper()
	id := uuid.New()
	h.exec(`INSERT INTO equipment_types(id,tenant_id,name,default_rental_price_day,shop_visible,shop_description) VALUES($1,$2,$3,$4,$5,'Text am Typ')`, id, h.tenant, name, price, visible)
	return id
}

func (h *shopHarness) pieces(kind uuid.UUID, count int, price int64) []uuid.UUID {
	h.t.Helper()
	ids := []uuid.UUID{}
	for i := range count {
		id := h.equipment(h.tenant, fmt.Sprintf("MH %d", i+1), 1, price, false)
		h.exec(`UPDATE equipment SET equipment_type_id=$2 WHERE id=$1`, id, kind)
		ids = append(ids, id)
	}
	return ids
}

func (h *shopHarness) busy(equipment uuid.UUID, from, until string) {
	h.t.Helper()
	h.exec(`INSERT INTO rental_allocations(id,tenant_id,project_id,equipment_id,quantity,starts_at,ends_at,status) VALUES($1,$2,$3,$4,1,$5::timestamptz,$6::timestamptz,'planned')`,
		uuid.New(), h.tenant, uuid.New(), equipment, from, until)
}

// articles asks like staff and the loans between companies do, without the public shop.
func (h *shopHarness) articles(lines ...shopLine) application.ShopQuote {
	h.t.Helper()
	code, raw := h.staff("manager", "POST", "/api/v1/equipment-articles/quote", shopLine{"start_date": "2030-05-01", "end_date": "2030-05-02", "lines": lines})
	var answer struct{ Data application.ShopQuote }
	if err := json.Unmarshal([]byte(raw), &answer); code != 200 || err != nil {
		h.t.Fatalf("quote %d %s", code, raw)
	}
	return answer.Data
}

func TestShopShowsOneCardPerType(t *testing.T) {
	h := newShopHarness(t)
	head := h.kind("Movinghead", 0, true)
	pieces := h.pieces(head, 5, 2000)
	h.busy(pieces[0], "2030-05-01", "2030-05-03")
	h.busy(pieces[1], "2030-05-02 12:00+02", "2030-05-06")
	h.kind("Ohne Geräte", 100, true)
	base := "?tenant_id=" + h.tenant.String()
	_, body := h.internal("GET", "/internal/v1/shop/items"+base, nil)
	if !strings.Contains(body, `"total":1`) || !strings.Contains(body, `"name":"Movinghead"`) || !strings.Contains(body, "Text am Typ") || strings.Contains(body, "MH 1") || !strings.Contains(body, `"photo_type_ids":["`+head.String()) {
		t.Fatalf("one card expected: %s", body)
	}
	if code, _ := h.internal("GET", "/internal/v1/shop/items/device/"+pieces[2].String()+base, nil); code != 404 {
		t.Fatalf("a single piece must not be reachable: %d", code)
	}

	line := func(quantity int) shopLine { return shopLine{"kind": "type", "id": head, "quantity": quantity} }
	three := h.articles(line(3)).Lines[0]
	if three.Available != 3 || len(three.Allocations) != 3 || len(three.Missing) != 0 || three.UnitPriceNet != 4000 || three.TotalNet != 12000 || three.Unit != "Stück" || len(three.Included) != 0 {
		t.Fatalf("three are free: %+v", three)
	}
	for _, a := range three.Allocations {
		if a.EquipmentID == pieces[0] || a.EquipmentID == pieces[1] || a.Quantity != 1 || a.Included {
			t.Fatalf("only free pieces: %+v", a)
		}
	}
	four := h.articles(line(4)).Lines[0]
	if four.Available != 3 || len(four.Allocations) != 3 || len(four.Missing) != 1 || four.Missing[0].Name != "Movinghead" || four.Missing[0].Quantity != 1 {
		t.Fatalf("one is missing: %+v", four)
	}
	shared := h.articles(line(2), line(2))
	if shared.Lines[0].Available != 2 || shared.Lines[1].Available != 1 || len(shared.Lines[1].Missing) != 1 {
		t.Fatalf("two lines share the pieces: %+v", shared)
	}
	if code, _ := h.staff("user", "POST", "/api/v1/equipment-articles/quote", shopLine{}); code != 403 {
		t.Fatalf("prices are for managers: %d", code)
	}
}

func TestShopTypePriceAndAccessories(t *testing.T) {
	h := newShopHarness(t)
	head, cables := h.kind("Movinghead", 1500, false), h.kind("Kabel", 0, true)
	pieces, cable := h.pieces(head, 3, 2000), h.pieces(cables, 2, 0)
	clamp, bag := h.equipment(h.tenant, "Haken", 50, 0, false), h.equipment(h.tenant, "Tasche", 50, 0, false)
	for i, piece := range pieces {
		h.exec(`INSERT INTO equipment_accessories(tenant_id,equipment_id,accessory_id,quantity,required) VALUES($1,$2,$3,2,true),($1,$2,$4,1,false),($1,$2,$5,1,false)`, h.tenant, piece, clamp, cable[0], cable[1])
		if i == 0 {
			h.exec(`INSERT INTO equipment_accessories(tenant_id,equipment_id,accessory_id,quantity,required) VALUES($1,$2,$3,1,true)`, h.tenant, piece, bag)
		}
	}
	quote := func(quantity int) application.ShopQuotedLine {
		return h.articles(shopLine{"kind": "type", "id": head, "quantity": quantity}).Lines[0]
	}
	line := quote(2)
	if line.UnitPriceNet != 4000 || len(line.Included) != 1 || line.Included[0].Name != "Haken" || line.Included[0].Quantity != 2 {
		t.Fatalf("accessories every piece has go along: %+v", line)
	}
	if got := line.Allocations; len(got) != 3 || got[0].EquipmentID != clamp || got[0].Quantity != 4 || !got[0].Included {
		t.Fatalf("accessories are allocated: %+v", got)
	}
	// The quantity discount counts all pieces of the position.
	category := uuid.New()
	h.exec(`INSERT INTO categories(id,tenant_id,name) VALUES($1,$2,'Licht')`, category, h.tenant)
	h.exec(`UPDATE equipment SET category_id=$1 WHERE equipment_type_id=$2`, category, head)
	h.exec(`INSERT INTO price_rules(id,tenant_id,category_id,base_price_day,quantity_tiers,is_active) VALUES($1,$2,$3,1000,'[{"from_quantity":3,"discount_bp":1000}]',true)`, uuid.New(), h.tenant, category)
	if few, many := quote(2), quote(3); few.UnitPriceNet != 2000 || many.UnitPriceNet != 1800 || many.TotalNet != 5400 {
		t.Fatalf("quantity discount: %+v %+v", few, many)
	}
	h.exec(`UPDATE price_rules SET is_active=false`)
	// Different prices per piece: the price of the type counts.
	h.exec(`UPDATE equipment SET rental_price_day=9999 WHERE id=$1`, pieces[0])
	if line := quote(1); !line.Priced || line.UnitPriceNet != 3000 {
		t.Fatalf("price of the type: %+v", line)
	}
	h.exec(`UPDATE equipment_types SET default_rental_price_day=0 WHERE id=$1`, head)
	if line := quote(1); line.Priced || line.UnitPriceNet != 0 {
		t.Fatalf("no clear price: %+v", line)
	}

	h.exec(`UPDATE equipment_types SET shop_visible=true WHERE id=$1`, head)
	_, body := h.internal("GET", "/internal/v1/shop/items/type/"+head.String()+"?tenant_id="+h.tenant.String(), nil)
	if strings.Count(body, `"name":"Kabel"`) != 1 || !strings.Contains(body, cables.String()) || strings.Contains(body, "Tasche") || !strings.Contains(body, "Haken") {
		t.Fatalf("suggestions name the type once: %s", body)
	}
}

func TestShopSwitchesWholeTypes(t *testing.T) {
	h := newShopHarness(t)
	head, box := h.kind("Movinghead", 100, false), h.equipment(h.tenant, "Box", 1, 100, false)
	h.pieces(head, 3, 100)
	if _, body := h.staff("admin", "GET", "/api/v1/equipment-shop", nil); !strings.Contains(body, `"total":2`) || !strings.Contains(body, `"kind":"type"`) || !strings.Contains(body, `"day_price_net":100`) {
		t.Fatalf("overview %s", body)
	}
	change := shopLine{"items": []any{shopLine{"kind": "type", "id": head}, shopLine{"kind": "device", "id": box}}, "visible": true}
	if code, body := h.staff("manager", "POST", "/api/v1/equipment-shop/changes", change); code != 204 {
		t.Fatalf("%d %s", code, body)
	}
	if _, body := h.internal("GET", "/internal/v1/shop/items?tenant_id="+h.tenant.String(), nil); !strings.Contains(body, `"total":2`) {
		t.Fatalf("both are offered: %s", body)
	}
	foreign := shopLine{"items": []any{shopLine{"kind": "type", "id": uuid.New()}}, "visible": true}
	if code, _ := h.staff("manager", "POST", "/api/v1/equipment-shop/changes", foreign); code != 404 {
		t.Fatalf("unknown type: %d", code)
	}
}

// Migration 030 releases a type only if nothing about it was held back.
func TestShopMigrationTakesOverSwitches(t *testing.T) {
	h := newShopHarness(t)
	all, part := h.kind("Alle", 0, false), h.kind("Teilweise", 0, false)
	h.pieces(all, 2, 0)
	some := h.pieces(part, 2, 0)
	h.exec(`UPDATE equipment SET shop_visible=true WHERE equipment_type_id=$1 OR id=$2`, all, some[0])
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "030_shop_types.sql"))
	if err != nil {
		t.Fatal(err)
	}
	h.exec(`ALTER TABLE equipment_types DROP COLUMN shop_visible, DROP COLUMN shop_description`)
	h.exec(string(raw))
	for id, want := range map[uuid.UUID]string{all: "true Für den Shop", part: "false Für den Shop"} {
		var got string
		if err := h.pool.QueryRow(context.Background(), `SELECT shop_visible||' '||shop_description FROM equipment_types WHERE id=$1`, id).Scan(&got); err != nil || got != want {
			t.Fatalf("got %q, want %q, %v", got, want, err)
		}
	}
}
