package postgres

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/pkg/common/peer"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/infrastructure/peers"
)

const shopKey = "test-only-credential-with-32-chars!!"

type article struct {
	name  string
	price int64 // 0: on request
	free  int
}

// installation plays all neighbouring services the way they really answer.
type installation struct {
	*httptest.Server
	mu       sync.Mutex
	tenant   uuid.UUID
	email    string
	articles map[string]article // kind/id
	quotes   map[string]map[string]any
	items    map[string]any
	projects map[string]string // quote -> project
	created  int               // quotes and projects written
	down     string            // path that fails
	mails    []map[string]any
	mailing  string // outcome of the next mails
	notices  []notify.Message
	quote    map[string]any // last request for a quote
	project  map[string]any // last from-quote request
	auth     map[string]bool
	roads    []map[string]any // asked distances
}

func (n *installation) answer(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (n *installation) fail(w http.ResponseWriter, status int, message string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": map[bool]string{true: "NOT_FOUND", false: "TEST"}[status == 404], "message": message}})
}

func (n *installation) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	body := map[string]any{}
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &body)
	path := r.URL.Path
	if n.down != "" && strings.Contains(path, n.down) {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if strings.HasPrefix(path, "/internal/") {
		if r.Header.Get("X-Service-Credential") != shopKey {
			n.fail(w, 401, "Schlüssel fehlt")
			return
		}
	} else {
		n.auth[r.Header.Get("Authorization")] = true
	}
	switch {
	case path == "/internal/v1/shop/company":
		n.answer(w, 200, map[string]any{"tenant_id": n.tenant, "name": "Verleih Beispiel", "street": "Weg 1", "zip": "12345", "city": "Ort", "email": n.email, "hosting": "geheim", "kleinunternehmer": false})
	case path == "/internal/v1/shop/categories":
		n.answer(w, 200, []any{})
	case path == "/internal/v1/shop/items":
		list := []any{}
		for key, a := range n.articles {
			kind, id, _ := strings.Cut(key, "/")
			list = append(list, map[string]any{"kind": kind, "id": id, "name": a.name, "description": "Text", "purchase_price": 9876543210, "stock": 9876543211})
		}
		n.answer(w, 200, list)
	case strings.HasPrefix(path, "/internal/v1/shop/items/"):
		key := strings.TrimPrefix(path, "/internal/v1/shop/items/")
		a, ok := n.articles[key]
		if !ok {
			n.fail(w, 404, "Der Eintrag wurde nicht gefunden.")
			return
		}
		kind, id, _ := strings.Cut(key, "/")
		n.answer(w, 200, map[string]any{"kind": kind, "id": id, "name": a.name, "serial_number": "SN-1", "included": []any{map[string]any{"name": "Kabel", "unit": "Stück", "quantity": 1}}})
	case path == "/internal/v1/shop/quote":
		lines := []any{}
		for _, entry := range body["lines"].([]any) {
			line := entry.(map[string]any)
			a, found := n.articles[line["kind"].(string)+"/"+line["id"].(string)]
			wanted := int(line["quantity"].(float64))
			lines = append(lines, map[string]any{"kind": line["kind"], "id": line["id"], "quantity": wanted, "found": found, "name": a.name, "unit": "Stück", "available": min(a.free, wanted),
				"priced": a.price > 0, "unit_price_net": a.price, "category": "Lichttechnik", "day_rate_net": a.price / 2, "consumable": a.name == "Tape", "included": []any{map[string]any{"name": "Kabel", "unit": "Stück", "quantity": 1}},
				"allocations": []any{map[string]any{"equipment_id": uuid.New(), "name": "SN-1"}}})
		}
		n.answer(w, 200, map[string]any{"days": 2, "lines": lines})
	case path == "/internal/v1/shop/photos":
		n.answer(w, 200, []any{})
	case strings.HasPrefix(path, "/internal/v1/shop/photos/"):
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("jpeg"))
	case path == "/internal/v1/shop/distance":
		n.roads = append(n.roads, body)
		if strings.Contains(body["to"].(string), "Nirgendwo") {
			n.fail(w, 400, "Die Zieladresse wurde nicht gefunden")
			return
		}
		n.answer(w, 200, map[string]any{"distance_km": 41.2})
	case path == "/internal/v1/notifications":
		var m notify.Message
		_ = json.Unmarshal(raw, &m)
		n.notices = append(n.notices, m)
		n.answer(w, 201, map[string]any{})
	case path == "/internal/v1/email":
		n.mails = append(n.mails, body)
		n.answer(w, 200, map[string]string{"status": n.mailing, "code": "test"})
	case path == "/api/v1/quotes" && r.Method == "POST":
		n.quote = body
		order := body["shop_order_id"].(string)
		if n.quotes[order] == nil {
			n.created++
			id := uuid.NewString()
			n.quotes[order] = map[string]any{"id": id, "quote_number": "AN-1", "status": "draft", "total_net": 1, "project_id": nil, "customer_id": body["customer_id"], "customer_name": body["customer_name"]}
			n.quotes[id], n.items[id] = n.quotes[order], body["items"]
		}
		n.answer(w, 201, n.quotes[order])
	case strings.HasPrefix(path, "/api/v1/quotes/"):
		parts := strings.Split(strings.TrimPrefix(path, "/api/v1/quotes/"), "/")
		quote := n.quotes[parts[0]]
		switch {
		case quote == nil:
			n.fail(w, 404, "Der Eintrag wurde nicht gefunden.")
			return
		case len(parts) == 2 && parts[1] == "items":
			n.answer(w, 200, n.items[parts[0]])
			return
		case len(parts) == 2 && parts[1] == "status":
			steps := map[string]string{"draft": "sent", "sent": "accepted"}
			if steps[quote["status"].(string)] != body["status"] {
				n.fail(w, 409, "Dieser Statuswechsel ist nicht möglich.")
				return
			}
			quote["status"] = body["status"]
		case len(parts) == 2 && parts[1] == "project":
			quote["project_id"] = body["project_id"]
		}
		n.answer(w, 200, quote)
	case path == "/api/v1/projects/from-quote":
		quote := body["quote_id"].(string)
		if n.projects[quote] == "" {
			n.created++
			n.projects[quote], n.project = uuid.NewString(), body
		}
		n.answer(w, 201, map[string]any{"project": map[string]any{"id": n.projects[quote]}, "shortages": []any{}, "unmatched_positions": []any{}})
	case strings.HasPrefix(path, "/api/v1/projects/personal-data/preview"):
		n.answer(w, 200, map[string]any{"open": []any{}, "removes": []any{}, "keeps": []any{}})
	case strings.HasPrefix(path, "/api/v1/projects/personal-data"):
		w.WriteHeader(204)
	case strings.HasPrefix(path, "/api/v1/"):
		n.answer(w, 200, []any{})
	default:
		w.WriteHeader(500)
	}
}

type shopTest struct {
	*testing.T
	near   *installation
	repo   *ShopRepo
	router chi.Router
	worker *application.ShopWorker
	now    time.Time
	device string // 10 Euro net per piece, 5 free
	open   string // no price
}

const tapeArticle = "device/11111111-2222-4333-8444-555555555555"

func newShopTest(t *testing.T, client *redis.Client) *shopTest {
	t.Helper()
	pool, ctx := customerPool(t), context.Background()
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	n := &installation{tenant: uuid.New(), email: "firma@example.test", quotes: map[string]map[string]any{}, items: map[string]any{}, projects: map[string]string{}, auth: map[string]bool{}, mailing: "accepted"}
	device, open := "type/"+uuid.NewString(), "set/"+uuid.NewString()
	n.articles = map[string]article{device: {"Movinghead", 1000, 5}, open: {"Bühne", 0, 1}, tapeArticle: {"Tape", 990, 9}}
	n.Server = httptest.NewServer(n)
	t.Cleanup(n.Close)
	s := &shopTest{T: t, near: n, repo: NewShopRepo(pool), device: device, open: open, now: time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)}
	log := zerolog.Nop()
	catalog := peers.NewShopCatalog(peers.ShopURLs{Auth: n.URL, Inventory: n.URL, Document: n.URL, Notification: n.URL, Transport: n.URL}, shopKey)
	near := peer.New(n.URL, "Der Dienst")
	service := application.NewShopService(s.repo, catalog, peers.NewShopBooking(near, near), nil, log).WithClock(func() time.Time { return s.now })
	s.worker = application.NewShopWorker(s.repo, catalog, notify.New(n.URL, shopKey), catalog, "https://app.example.test/", log)
	customers, contacts, notes := NewCustomerRepo(pool), NewContactRepo(pool), NewNoteRepo(pool)
	pass := func(next http.Handler) http.Handler { return next }
	ok := func(http.ResponseWriter, *http.Request) {}
	handler := httphandler.NewShopHandler(service)
	router := httphandler.NewRouter(httphandler.NewCustomerHandler(application.NewCustomerService(customers, log), log),
		httphandler.NewContactHandler(application.NewContactService(contacts, notes, log), log), ok, ok, testutil.TestJWTMiddleware(), pass, pass, pass,
		httphandler.PersonalDataRoutes(application.NewPersonalDataService(customers, contacts, notes, NewPersonalDataRepo(pool), peers.New(near, near), log).WithShop(s.repo)),
		handler.StaffRoutes)
	if client == nil {
		client = redis.NewClient(&redis.Options{Addr: testRedis(t)})
		t.Cleanup(func() { _ = client.Close() })
	}
	handler.RegisterPublic(router, client)
	s.router = router
	return s
}

func (s *shopTest) request(method, path, address string, body any, prepare func(*http.Request)) (int, string) {
	raw, _ := json.Marshal(body)
	request := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	request.RemoteAddr = address + ":1234"
	if prepare != nil {
		prepare(request)
	}
	recorder := httptest.NewRecorder()
	s.router.ServeHTTP(recorder, request)
	return recorder.Code, recorder.Body.String()
}

// visitor calls the public shop from a new address, so quotas do not interfere.
func (s *shopTest) visitor(method, path string, body any) (int, string) {
	return s.request(method, "/api/v1/public/shop"+path, newAddress(), body, nil)
}

// newAddress is unused: the counters outlive a test run.
func newAddress() string {
	id := uuid.New()
	return "2001:db8:" + hexPair(id[0], id[1]) + ":" + hexPair(id[2], id[3]) + "::1"
}

func hexPair(a, b byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[a>>4], digits[a&15], digits[b>>4], digits[b&15]})
}

func (s *shopTest) withToken(method, path, token string) (int, string) {
	return s.request(method, "/api/v1/public/shop"+path, newAddress(), nil, func(r *http.Request) { r.Header.Set(httphandler.OrderTokenHeader, token) })
}

func (s *shopTest) staff(role string, tenant uuid.UUID, method, path string, body any) (int, string) {
	return s.request(method, "/api/v1/shop"+path, "198.51.100.8", body, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "a@test.example", role))
	})
}

func (s *shopTest) want(code int, answer string, want int) string {
	s.Helper()
	if code != want {
		s.Fatalf("%d statt %d: %s", code, want, answer)
	}
	return answer
}

func (s *shopTest) settings(change func(*domain.ShopSettings)) {
	s.Helper()
	settings := *domain.DefaultShopSettings(s.near.tenant)
	settings.Enabled = true
	if change != nil {
		change(&settings)
	}
	code, answer := s.staff("admin", s.near.tenant, "PUT", "/settings", settings)
	s.want(code, answer, 200)
}

// order is a complete request for the given pieces of the priced article.
func (s *shopTest) order(quantity int, gross int64) map[string]any {
	kind, id, _ := strings.Cut(s.device, "/")
	order := map[string]any{"operation_id": uuid.New(), "mode": "request", "start": "2026-05-04", "end": "2026-05-05", "lines": []any{map[string]any{"kind": kind, "id": id, "quantity": quantity}},
		"name": "Erika Muster", "email": "erika@example.test", "phone": "0123", "street": "Weg 2", "zip": "54321", "city": "Stadt", "fulfilment": "pickup", "remark": "<b>Bitte früh</b>"}
	if gross > 0 {
		order["expected_gross"] = gross
	}
	return order
}

type sent struct {
	Data struct{ Number, Token string }
}

func (s *shopTest) place(order map[string]any) sent {
	s.Helper()
	code, answer := s.visitor("POST", "/orders", order)
	var receipt sent
	if err := json.Unmarshal([]byte(s.want(code, answer, 201)), &receipt); err != nil || len(receipt.Data.Token) != 43 {
		s.Fatalf("%v %s", err, answer)
	}
	return receipt
}

func (s *shopTest) placed(token string) uuid.UUID {
	s.Helper()
	order, err := s.repo.ByToken(context.Background(), s.near.tenant, token)
	if err != nil {
		s.Fatal(err)
	}
	return order.ID
}
