package httphandler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
)

const shopCredential = "test-only-credential-with-32-chars!!"

type shopHarness struct {
	t      *testing.T
	pool   *pgxpool.Pool
	router *chi.Mux
	tenant uuid.UUID
}

func newShopHarness(t *testing.T) *shopHarness {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for shop tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	schema := "shop_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgxpool.ParseConfig(dsn)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	if err := database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	pricing := application.NewPricingService(postgres.NewPriceRuleRepo(pool), nil, zerolog.Nop())
	router := chi.NewRouter()
	httphandler.NewShopHandler(application.NewShopService(postgres.NewShopRepo(pool), pricing)).Register(router, testutil.TestJWTMiddleware(), shopCredential)
	return &shopHarness{t: t, pool: pool, router: router, tenant: uuid.New()}
}

func (h *shopHarness) exec(query string, args ...any) {
	h.t.Helper()
	if _, err := h.pool.Exec(context.Background(), query, args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *shopHarness) equipment(tenant uuid.UUID, name string, quantity int, price int64, visible bool) uuid.UUID {
	h.t.Helper()
	id := uuid.New()
	h.exec(`INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active,rental_price_day,purchase_price,serial_number,barcode,notes,shop_visible,shop_description)
		VALUES ($1,$2,$3,'available','operational',$4,$4,true,$5,987654,'GEHEIM-SN','GEHEIM-'||left(md5(random()::text),8),'GEHEIM-NOTIZ',$6,'Für den Shop')`, id, tenant, name, quantity, price, visible)
	return id
}

func (h *shopHarness) internal(method, path string, body any) (int, string) {
	req := testutil.NewJSONRequest(method, path, body)
	req.Header.Set("X-Service-Credential", shopCredential)
	res := httptest.NewRecorder()
	h.router.ServeHTTP(res, req)
	return res.Code, res.Body.String()
}

func (h *shopHarness) staff(role, method, path string, body any) (int, string) {
	req := testutil.WithAuth(testutil.NewJSONRequest(method, path, body), uuid.New(), h.tenant, "a@example.test", role)
	res := httptest.NewRecorder()
	h.router.ServeHTTP(res, req)
	return res.Code, res.Body.String()
}

func TestShopOffersOnlyWhatIsSwitchedOn(t *testing.T) {
	h := newShopHarness(t)
	stranger, parent, child, unused := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	h.exec(`INSERT INTO categories(id,tenant_id,name,parent_id) VALUES ($1,$4,'Licht',NULL),($2,$4,'Scheinwerfer',$1),($3,$4,'Intern',NULL)`, parent, child, unused, h.tenant)
	lamp := h.equipment(h.tenant, "Lampe 100%", 7, 1000, true)
	h.exec(`UPDATE equipment SET category_id=$2 WHERE id=$1`, lamp, child)
	hidden := h.equipment(h.tenant, "Versteckt", 5, 1000, false)
	archived := h.equipment(h.tenant, "Archiviert", 5, 1000, true)
	h.exec(`UPDATE equipment SET is_active=false WHERE id=$1`, archived)
	retired := h.equipment(h.tenant, "Ausgemustert", 5, 1000, true)
	h.exec(`UPDATE equipment SET status='retired' WHERE id=$1`, retired)
	foreign := h.equipment(stranger, "Fremd", 5, 1000, true)
	cable := h.equipment(h.tenant, "Kabel", 50, 0, false)
	gel := h.equipment(h.tenant, "Farbfolie", 9, 100, true)
	secret := h.equipment(h.tenant, "Geheimes Zubehör", 9, 100, false)
	h.exec(`INSERT INTO equipment_accessories(tenant_id,equipment_id,accessory_id,quantity,required) VALUES($1,$2,$3,2,true),($1,$2,$4,1,false),($1,$2,$5,1,false)`, h.tenant, lamp, cable, gel, secret)

	base := "?tenant_id=" + h.tenant.String()
	code, body := h.internal("GET", "/internal/v1/shop/items"+base, nil)
	if code != 200 || !strings.Contains(body, `"total":2`) || !strings.Contains(body, lamp.String()) || !strings.Contains(body, gel.String()) {
		t.Fatalf("items %d %s", code, body)
	}
	_, detail := h.internal("GET", "/internal/v1/shop/items/device/"+lamp.String()+base, nil)
	if !strings.Contains(detail, "Kabel") || !strings.Contains(detail, "Farbfolie") || strings.Contains(detail, "Geheimes") {
		t.Fatalf("detail %s", detail)
	}
	for _, leaked := range []string{"GEHEIM", "987654", "quantity_total", "serial", "barcode", "purchase", "day_price", "visible"} {
		if strings.Contains(body+detail, leaked) {
			t.Fatalf("%q was disclosed: %s %s", leaked, body, detail)
		}
	}
	for _, id := range []uuid.UUID{hidden, archived, retired, foreign, uuid.New()} {
		if code, body := h.internal("GET", "/internal/v1/shop/items/device/"+id.String()+base, nil); code != 404 {
			t.Fatalf("hidden item: %d %s", code, body)
		}
	}
	for query, want := range map[string]int{"&search=100%25": 1, "&search=100_": 0, "&category_id=" + parent.String(): 1, "&category_id=" + unused.String(): 0, "&kind=set": 0, "&search=shop": 2} {
		_, body := h.internal("GET", "/internal/v1/shop/items"+base+query, nil)
		var answer struct{ Data []any }
		if err := json.Unmarshal([]byte(body), &answer); err != nil || len(answer.Data) != want {
			t.Fatalf("%s: %s", query, body)
		}
	}
	if _, body := h.internal("GET", "/internal/v1/shop/categories"+base, nil); !strings.Contains(body, "Licht") || !strings.Contains(body, "Scheinwerfer") || strings.Contains(body, "Intern") {
		t.Fatalf("categories %s", body)
	}

	// Only services with the credential get in, a signed-in admin does not.
	req := testutil.WithAuth(testutil.NewJSONRequest("GET", "/internal/v1/shop/items"+base, nil), uuid.New(), h.tenant, "a@example.test", "admin")
	res := httptest.NewRecorder()
	if h.router.ServeHTTP(res, req); res.Code != http.StatusUnauthorized {
		t.Fatalf("without credential: %d", res.Code)
	}
}

func TestShopQuoteSharesStockAndHidesIt(t *testing.T) {
	h := newShopHarness(t)
	kind, bundle := uuid.New(), uuid.New()
	h.exec(`INSERT INTO equipment_types(id,tenant_id,name,default_rental_price_day,shop_visible) VALUES($1,$2,'Box',500,true)`, kind, h.tenant)
	box := h.equipment(h.tenant, "Box", 3, 700, true)
	h.exec(`UPDATE equipment SET equipment_type_id=$2 WHERE id=$1`, box, kind)
	h.exec(`INSERT INTO equipment_bundles(id,tenant_id,name,is_active,shop_visible) VALUES($1,$2,'Paar',true,true)`, bundle, h.tenant)
	h.exec(`INSERT INTO equipment_bundle_items(id,bundle_id,equipment_type_id,quantity) VALUES($1,$2,$3,2)`, uuid.New(), bundle, kind)
	free := h.equipment(h.tenant, "Ohne Preis", 400, 0, true)
	hidden := h.equipment(h.tenant, "Versteckt", 3, 700, false)

	type line = map[string]any
	quote := func(extra line, lines ...line) application.ShopQuote {
		t.Helper()
		body := line{"tenant_id": h.tenant, "start_date": "2030-05-01", "end_date": "2030-05-02", "lines": lines}
		for key, value := range extra {
			body[key] = value
		}
		code, raw := h.internal("POST", "/internal/v1/shop/quote", body)
		var answer struct{ Data application.ShopQuote }
		if err := json.Unmarshal([]byte(raw), &answer); code != 200 || err != nil {
			t.Fatalf("quote %d %s", code, raw)
		}
		if strings.Contains(raw, "400") && !strings.Contains(raw, "1400") {
			t.Fatalf("the stock was disclosed: %s", raw)
		}
		return answer.Data
	}
	device := func(id uuid.UUID, quantity int) line { return line{"kind": "device", "id": id, "quantity": quantity} }
	set := line{"kind": "set", "id": bundle, "quantity": 1}

	boxes := func(quantity int) line { return line{"kind": "type", "id": kind, "quantity": quantity} }
	cart := quote(nil, boxes(2), set, device(free, 5), device(hidden, 1))
	if cart.Days != 2 || cart.Lines[0].Available != 2 || cart.Lines[0].UnitPriceNet != 1400 || cart.Lines[0].TotalNet != 2800 {
		t.Fatalf("device %+v", cart)
	}
	if l := cart.Lines[1]; l.Available != 0 || !l.Priced || l.UnitPriceNet != 2000 || len(l.Included) != 1 || l.Included[0].Quantity != 2 {
		t.Fatalf("the set shares the boxes: %+v", l)
	}
	if l := cart.Lines[2]; l.Available != 5 || l.Priced {
		t.Fatalf("without price %+v", l)
	}
	if l := cart.Lines[3]; l.Found || l.Name != "" || l.Priced || l.UnitPriceNet != 0 || l.Available != 0 {
		t.Fatalf("hidden item %+v", l)
	}
	if alone := quote(line{"separate": true}, boxes(9), set); alone.Lines[0].Available != 3 || alone.Lines[1].Available != 1 {
		t.Fatalf("separate %+v", alone)
	}
	accepted := quote(line{"accepted": true}, set, line{"kind": "set", "id": bundle, "quantity": 1}, device(hidden, 1))
	if l := accepted.Lines[0]; len(l.Allocations) != 1 || l.Allocations[0].EquipmentID != box || l.Allocations[0].Quantity != 2 || len(l.Missing) != 0 {
		t.Fatalf("first set %+v", l)
	}
	if l := accepted.Lines[1]; len(l.Missing) != 1 || l.Missing[0].Quantity != 1 {
		t.Fatalf("second set %+v", l)
	}
	if l := accepted.Lines[2]; !l.Found || len(l.Allocations) != 1 {
		t.Fatalf("an accepted item may have left the shop: %+v", l)
	}
	if l := quote(nil, device(box, 1)).Lines[0]; l.Found {
		t.Fatalf("an item with a type is not offered on its own: %+v", l)
	}
	many := []line{}
	for range 51 {
		many = append(many, device(box, 1))
	}
	for name, body := range map[string]line{
		"too many":  {"tenant_id": h.tenant, "start_date": "2030-05-01", "end_date": "2030-05-02", "lines": many},
		"too long":  {"tenant_id": h.tenant, "start_date": "2030-05-01", "end_date": "2031-05-10", "lines": []line{device(box, 1)}},
		"too much":  {"tenant_id": h.tenant, "start_date": "2030-05-01", "end_date": "2030-05-02", "lines": []line{device(box, 1001)}},
		"wrong way": {"tenant_id": h.tenant, "start_date": "2030-05-03", "end_date": "2030-05-02", "lines": []line{device(box, 1)}},
	} {
		if code, raw := h.internal("POST", "/internal/v1/shop/quote", body); code != 400 {
			t.Fatalf("%s: %d %s", name, code, raw)
		}
	}
}

func TestShopOverviewIsForManagers(t *testing.T) {
	h := newShopHarness(t)
	lamp, box := h.equipment(h.tenant, "Lampe", 1, 1000, false), h.equipment(h.tenant, "Box", 1, 0, false)
	bundle, kind := uuid.New(), uuid.New()
	h.exec(`INSERT INTO equipment_types(id,tenant_id,name) VALUES($1,$2,'Typ')`, kind, h.tenant)
	h.exec(`INSERT INTO equipment_bundles(id,tenant_id,name,is_active) VALUES($1,$2,'Set',true)`, bundle, h.tenant)
	h.exec(`INSERT INTO equipment_bundle_items(id,bundle_id,equipment_type_id,quantity) VALUES($1,$2,$3,1)`, uuid.New(), bundle, kind)
	foreign := h.equipment(uuid.New(), "Fremd", 1, 1000, false)

	for _, role := range []string{"user", "viewer"} {
		if code, _ := h.staff(role, "GET", "/api/v1/equipment-shop", nil); code != 403 {
			t.Fatalf("%s: %d", role, code)
		}
		if code, _ := h.staff(role, "POST", "/api/v1/equipment-shop/changes", map[string]any{}); code != 403 {
			t.Fatalf("%s: %d", role, code)
		}
	}
	change := func(body map[string]any) int {
		code, _ := h.staff("manager", "POST", "/api/v1/equipment-shop/changes", body)
		return code
	}
	ref := func(kind string, id uuid.UUID) map[string]any { return map[string]any{"kind": kind, "id": id} }
	all := []any{ref("device", lamp), ref("device", box), ref("set", bundle)}
	if code := change(map[string]any{"items": append(all, ref("device", foreign)), "visible": true}); code != 404 {
		t.Fatalf("foreign item: %d", code)
	}
	if _, body := h.staff("admin", "GET", "/api/v1/equipment-shop?visible=true", nil); !strings.Contains(body, `"data":[]`) {
		t.Fatalf("a refused change must not change anything: %s", body)
	}
	if code := change(map[string]any{"items": all, "visible": true}); code != 204 {
		t.Fatalf("switch on: %d", code)
	}
	if code := change(map[string]any{"items": all, "description": "Text"}); code != 400 {
		t.Fatalf("one text for many: %d", code)
	}
	if code := change(map[string]any{"items": all[2:], "description": " Schönes Set "}); code != 204 {
		t.Fatalf("text: %d", code)
	}
	_, body := h.staff("manager", "GET", "/api/v1/equipment-shop?visible=true", nil)
	if !strings.Contains(body, `"total":3`) || !strings.Contains(body, `"description":"Schönes Set"`) || !strings.Contains(body, `"day_price_net":1000`) || !strings.Contains(body, `"day_price_net":null`) {
		t.Fatalf("overview %s", body)
	}
	var history int
	if err := h.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM equipment_history WHERE tenant_id=$1 AND action='inventory.shop'`, h.tenant).Scan(&history); err != nil || history != 2 {
		t.Fatalf("history %d %v", history, err)
	}
	if code, _ := h.staff("manager", "GET", fmt.Sprintf("/api/v1/equipment-shop?search=%s", strings.Repeat("x", 101)), nil); code != 400 {
		t.Fatalf("long search: %d", code)
	}
}
