package postgres

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

func testRedis(t *testing.T) string {
	t.Helper()
	options, err := redis.ParseURL(os.Getenv("TEST_REDIS_URL"))
	if err != nil {
		t.Skip("TEST_REDIS_URL required")
	}
	return options.Addr
}

func TestShopIsClosedUntilSwitchedOn(t *testing.T) {
	s := newShopTest(t, nil)
	calls := func(want int) {
		t.Helper()
		for _, call := range [][2]string{{"GET", "/"}, {"GET", "/categories"}, {"GET", "/items"}, {"GET", "/items/" + s.device}, {"GET", "/photos/" + uuid.NewString() + "/large"},
			{"POST", "/quote"}, {"POST", "/orders"}, {"GET", "/order"}, {"POST", "/order/cancel"}} {
			code, answer := s.visitor(call[0], call[1], map[string]any{})
			if (code == 404) != (want == 404) && !strings.HasPrefix(call[1], "/order") || want == 404 && (code != 404 || strings.Contains(strings.ToLower(answer), "shop")) {
				t.Fatalf("%v: %d %s", call, code, answer)
			}
		}
	}
	calls(404)
	s.near.email = ""
	code, answer := s.staff("admin", s.near.tenant, "PUT", "/settings", func() any { d := domain.DefaultShopSettings(s.near.tenant); d.Enabled = true; return d }())
	if s.want(code, answer, 409); !strings.Contains(answer, "E-Mail-Adresse") {
		t.Fatal(answer)
	}
	calls(404)
	s.near.email = "firma@example.test"
	if code, _ := s.staff("admin", uuid.New(), "PUT", "/settings", map[string]any{"enabled": true, "mode": "request", "pickup": true, "max_days": 5, "retention_days": 5}); code != 409 {
		t.Fatalf("fremde Firma öffnet den Shop: %d", code)
	}
	for role, want := range map[string]int{"manager": 403, "user": 403, "viewer": 403} {
		if code, _ := s.staff(role, s.near.tenant, "PUT", "/settings", map[string]any{}); code != want {
			t.Fatalf("%s: %d", role, code)
		}
	}
	for role, want := range map[string]int{"manager": 200, "user": 403, "viewer": 403} {
		if code, _ := s.staff(role, s.near.tenant, "GET", "/orders", nil); code != want {
			t.Fatalf("%s: %d", role, code)
		}
	}
	s.settings(nil)
	calls(200)
	s.settings(func(o *domain.ShopSettings) { o.Enabled = false })
	calls(404)
}

func TestShopShowsNothingInternal(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	kind, id, _ := strings.Cut(s.device, "/")
	for _, call := range []struct {
		method, path string
		body         any
	}{{"GET", "/", nil}, {"GET", "/items?start=2026-05-04&end=2026-05-05", nil}, {"GET", "/items/" + s.device, nil},
		{"POST", "/quote", map[string]any{"start": "2026-05-04", "end": "2026-05-05", "lines": []any{map[string]any{"kind": kind, "id": id, "quantity": 9}}}}} {
		code, answer := s.visitor(call.method, call.path, call.body)
		s.want(code, answer, 200)
		for _, secret := range []string{"SN-1", "serial", "purchase", "987654321", "stock", "allocations", "equipment_id", "tenant", "geheim", "lead_hours\":null"} {
			if strings.Contains(answer, secret) {
				t.Errorf("%s verrät %q: %s", call.path, secret, answer)
			}
		}
	}
	code, answer := s.visitor("POST", "/quote", map[string]any{"start": "2026-05-04", "end": "2026-05-05", "lines": []any{map[string]any{"kind": kind, "id": id, "quantity": 9}, map[string]any{"kind": "device", "id": uuid.New(), "quantity": 1}}})
	if s.want(code, answer, 200); !strings.Contains(answer, `"available":5`) || !strings.Contains(answer, `"found":false`) || !strings.Contains(answer, `"gross":10710`) {
		t.Fatal(answer)
	}
	if code, _ := s.visitor("GET", "/items/device/"+uuid.NewString(), nil); code != 404 {
		t.Fatalf("unbekannt: %d", code)
	}
	for name, body := range map[string]map[string]any{
		"zu früh": {"start": "2026-05-01", "end": "2026-05-05"}, "zu lang": {"start": "2026-05-04", "end": "2026-12-31"}, "verkehrt": {"start": "2026-05-05", "end": "2026-05-04"}, "leer": {},
	} {
		if body["lines"] = []any{map[string]any{"kind": kind, "id": id, "quantity": 1}}; body != nil {
			if code, answer := s.visitor("POST", "/quote", body); code != 400 {
				t.Errorf("%s: %d %s", name, code, answer)
			}
		}
	}
	many := make([]any, 51)
	for i := range many {
		many[i] = map[string]any{"kind": "device", "id": uuid.New(), "quantity": 1}
	}
	if code, _ := s.visitor("POST", "/quote", map[string]any{"start": "2026-05-04", "end": "2026-05-05", "lines": many}); code != 400 {
		t.Errorf("51 Positionen: %d", code)
	}
	if code, _ := s.visitor("POST", "/quote", map[string]any{"start": strings.Repeat("x", 70<<10)}); code != 400 {
		t.Errorf("großer Rumpf: %d", code)
	}
}

func TestShopOrderIsCheckedAgainAndStoredOnce(t *testing.T) {
	s, ctx := newShopTest(t, nil), context.Background()
	s.settings(func(o *domain.ShopSettings) { o.Terms = "Bedingungen eins" })
	version := (&domain.ShopSettings{Terms: "Bedingungen eins"}).TermsVersion()
	good := func(change func(map[string]any)) map[string]any {
		order := s.order(2, 2380)
		order["terms_version"], order["terms_accepted"] = version, true
		if change != nil {
			change(order)
		}
		return order
	}
	for name, c := range map[string]struct {
		change func(map[string]any)
		code   int
		text   string
	}{
		"anderer Preis":        {func(o map[string]any) { o["expected_gross"] = 2000 }, 409, "SHOP_PRICE_CHANGED"},
		"kein Preis genannt":   {func(o map[string]any) { delete(o, "expected_gross") }, 409, `"gross":2380`},
		"zu viele":             {func(o map[string]any) { o["lines"].([]any)[0].(map[string]any)["quantity"] = 6 }, 409, "SHOP_NOT_AVAILABLE"},
		"andere Betriebsart":   {func(o map[string]any) { o["mode"] = "order" }, 409, "SHOP_CHANGED"},
		"alte Mietbedingungen": {func(o map[string]any) { o["terms_version"] = "alt" }, 409, "SHOP_CHANGED"},
		"nicht zugestimmt":     {func(o map[string]any) { o["terms_accepted"] = false }, 400, "Mietbedingungen"},
		"Lieferung nicht im Haus": {func(o map[string]any) {
			o["fulfilment"], o["delivery_street"], o["delivery_zip"], o["delivery_city"] = "delivery", "a", "b", "c"
		}, 409, "SHOP_CHANGED"},
		"Köderfeld":     {func(o map[string]any) { o["website"] = "http://spam.example" }, 400, "BAD_REQUEST"},
		"ohne Name":     {func(o map[string]any) { o["name"] = " " }, 400, "Namen"},
		"falsche Mail":  {func(o map[string]any) { o["email"] = "x" }, 400, "E-Mail"},
		"Zeilenumbruch": {func(o map[string]any) { o["name"] = "A\nBcc: x@example.test" }, 400, "Zeichen"},
	} {
		if code, answer := s.visitor("POST", "/orders", good(c.change)); code != c.code || !strings.Contains(answer, c.text) {
			t.Errorf("%s: %d %s", name, code, answer)
		}
	}
	if orders, total, err := s.repo.List(ctx, s.near.tenant, domain.ShopOrderFilter{Page: 1, PerPage: 10}); err != nil || total != 0 || len(orders) != 0 {
		t.Fatalf("abgelehnte Bestellung gespeichert: %d %v", total, err)
	}

	// The same order sent several times at once stays one.
	order, tokens := good(nil), map[string]bool{}
	var mu sync.Mutex
	var group sync.WaitGroup
	for range 6 {
		group.Go(func() {
			code, answer := s.visitor("POST", "/orders", order)
			var receipt sent
			_ = json.Unmarshal([]byte(answer), &receipt)
			mu.Lock()
			defer mu.Unlock()
			if code != 201 || receipt.Data.Number != "WS-1001" {
				t.Errorf("%d %s", code, answer)
			}
			tokens[receipt.Data.Token] = true
		})
	}
	group.Wait()
	if len(tokens) != 1 {
		t.Fatalf("%d Bestellungen", len(tokens))
	}
	// Whoever only knows the operation learns nothing.
	order["email"] = "andere@example.test"
	if code, answer := s.visitor("POST", "/orders", order); code != 409 || strings.Contains(answer, "token") {
		t.Fatalf("fremde Wiederholung: %d %s", code, answer)
	}
	token := ""
	for token = range tokens {
	}
	stored, err := s.repo.ByToken(ctx, s.near.tenant, token)
	if err != nil || stored.TermsText != "Bedingungen eins" || stored.TermsAcceptedAt == nil || stored.TotalGross != 2380 || stored.Status != "open" || stored.Remark != "<b>Bitte früh</b>" {
		t.Fatalf("%+v %v", stored, err)
	}

	code, answer := s.withToken("GET", "/order", token)
	if s.want(code, answer, 200); !strings.Contains(answer, `"status":"received"`) || strings.Contains(answer, "erika") || strings.Contains(answer, "internal") {
		t.Fatal(answer)
	}
	for _, wrong := range []string{"", "x", strings.Repeat("a", 43), token[:42] + "\x00"} {
		if code, _ := s.withToken("GET", "/order", wrong); code != 404 {
			t.Errorf("%q: %d", wrong, code)
		}
	}
	for range 2 {
		code, answer = s.withToken("POST", "/order/cancel", token)
		if s.want(code, answer, 200); !strings.Contains(answer, `"status":"cancelled"`) {
			t.Fatal(answer)
		}
	}
}

func TestShopModeOrderNeedsEveryPrice(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(func(o *domain.ShopSettings) { o.Mode = "order" })
	kind, id, _ := strings.Cut(s.open, "/")
	order := s.order(1, 1190)
	order["mode"] = "order"
	s.place(order)
	order["operation_id"], order["lines"] = uuid.New(), append(order["lines"].([]any), map[string]any{"kind": kind, "id": id, "quantity": 1})
	if code, answer := s.visitor("POST", "/orders", order); code != 409 {
		t.Fatalf("Bestellung ohne Preis: %d %s", code, answer)
	}
	if code, _ := s.staff("admin", s.near.tenant, "PUT", "/settings", map[string]any{"mode": "order", "show_prices": false, "pickup": true, "max_days": 5, "retention_days": 5}); code != 400 {
		t.Fatalf("Bestellung ohne sichtbare Preise: %d", code)
	}
	// Hidden prices are hidden everywhere, but staff knows them.
	s.settings(func(o *domain.ShopSettings) { o.ShowPrices = false })
	receipt := s.place(s.order(1, 0))
	for _, path := range []string{"/items?start=2026-05-04&end=2026-05-05", "/order"} {
		code, answer := s.withToken("GET", path, receipt.Data.Token)
		if s.want(code, answer, 200); strings.Contains(answer, "1190") || strings.Contains(answer, "1000") {
			t.Fatalf("%s zeigt Preise: %s", path, answer)
		}
	}
	code, answer := s.staff("manager", s.near.tenant, "GET", "/orders/"+s.placed(receipt.Data.Token).String(), nil)
	if s.want(code, answer, 200); !strings.Contains(answer, `"unit_price_net":1000`) {
		t.Fatal(answer)
	}
}

func TestShopLimitsOpenOrdersAndCalls(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	var last sent
	for range domain.MaxOpenPerEmail {
		last = s.place(s.order(1, 1190))
	}
	if code, answer := s.visitor("POST", "/orders", s.order(1, 1190)); code != 429 || !strings.Contains(answer, "SHOP_LIMIT") {
		t.Fatalf("sechste offene Bestellung: %d %s", code, answer)
	}
	s.withToken("POST", "/order/cancel", last.Data.Token)
	s.place(s.order(1, 1190))

	id := uuid.New()
	address := "2001:db8:" + hexPair(id[0], id[1]) + ":" + hexPair(id[2], id[3]) + "::"
	codes := map[int]int{}
	for i := range 7 {
		order := s.order(1, 1190)
		order["email"] = uuid.NewString() + "@example.test"
		code, _ := s.request("POST", "/api/v1/public/shop/orders", address+string(rune('1'+i)), order, nil)
		codes[code]++
	}
	if codes[201] != 5 || codes[429] != 2 {
		t.Fatalf("Begrenzung je Anschluss: %v", codes)
	}
	broken := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 100 * time.Millisecond})
	defer broken.Close()
	down := newShopTest(t, broken)
	down.settings(nil)
	if code, _ := down.visitor("POST", "/orders", down.order(1, 1190)); code != 503 {
		t.Fatalf("Bestellung ohne Zähler: %d", code)
	}
	if code, _ := down.visitor("GET", "/items", nil); code != 200 {
		t.Fatalf("Katalog ohne Zähler: %d", code)
	}
}
