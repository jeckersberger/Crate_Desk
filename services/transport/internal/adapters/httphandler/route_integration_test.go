package httphandler_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

const routeKey = "test-key-0123456789"

// fakeRoutes answers like the address search and routing of api.heigit.org.
type fakeRoutes struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string
	// status replaces every answer when set.
	status int
}

func (f *fakeRoutes) seen() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "\n")
}

func newFakeRoutes(t *testing.T) *fakeRoutes {
	t.Helper()
	f := &fakeRoutes{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path+" "+r.URL.Query().Get("text")+" "+string(body))
		status := f.status
		f.mu.Unlock()
		if r.Header.Get("Authorization") != routeKey {
			status = http.StatusForbidden
		}
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"no"}`))
			return
		}
		if r.URL.Path == "/pelias/v1/search" {
			text := r.URL.Query().Get("text")
			switch {
			case strings.Contains(text, "Nirgendwo"):
				_, _ = w.Write([]byte(`{"features":[]}`))
			case strings.Contains(text, "Insel"):
				_, _ = w.Write([]byte(`{"features":[{"geometry":{"coordinates":[7.0,54.0]},"properties":{"label":"Insel","layer":"locality"}}]}`))
			default:
				_ = json.NewEncoder(w).Encode(object{"features": []object{{"geometry": object{"coordinates": []float64{11.1, 49.4}}, "properties": object{"label": text, "layer": "address"}}}})
			}
			return
		}
		if strings.Contains(string(body), "[7,54]") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":2010,"message":"Could not find routable point"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"routes":[{"summary":{"distance":45283.4,"duration":2461.2}}]}`))
	}))
	t.Cleanup(f.Close)
	return f
}

func (a api) fails(status int, part, method, path string, body interface{}) {
	a.t.Helper()
	code, _, message := a.call(method, path, body)
	if code != status || !strings.Contains(message, part) {
		a.t.Fatalf("%s %s: %d %q, want %d with %q", method, path, code, message, status, part)
	}
}

func TestPostgresRoutePlanning(t *testing.T) {
	a := newAPI(t)
	settings, plan := "/transport-orders/route-settings", "/transport-orders/route"
	drive := object{"from": "Hauptstr. 1\n90000 Musterstadt", "to": "Messeplatz 1, Nürnberg"}

	if got := a.must(200, "GET", settings, nil).(object); got["configured"] != false {
		t.Fatalf("settings before setup: %v", got)
	}
	a.fails(409, "noch nicht eingerichtet", "POST", plan, drive)
	if a.routes.seen() != "" {
		t.Fatal("addresses left the server without a key")
	}

	manager := a
	manager.role = "manager"
	manager.must(403, "PUT", settings, object{"key": routeKey})
	a.fails(400, "Format", "PUT", settings, object{"key": "kurz"})
	a.fails(400, "nimmt den Schlüssel nicht an", "PUT", settings, object{"key": "wrong-key-0123456789"})
	if a.must(200, "GET", settings, nil).(object)["configured"] != false {
		t.Fatal("a rejected key was stored")
	}
	saved := a.must(200, "PUT", settings, object{"key": " " + routeKey + " "}).(object)
	if len(saved) != 1 || saved["configured"] != true {
		t.Fatalf("settings must only say whether a key exists: %v", saved)
	}

	route := manager.must(200, "POST", plan, drive).(object)
	if route["distance_km"] != 45.3 || route["minutes"] != 42.0 || route["from"].(object)["label"] != "Hauptstr. 1, 90000 Musterstadt" || route["from"].(object)["exact"] != true {
		t.Fatalf("route: %v", route)
	}
	if seen := a.routes.seen(); !strings.Contains(seen, "driving-car") || strings.Contains(seen, "driving-hgv") {
		t.Fatalf("calls: %s", seen)
	}
	manager.must(200, "POST", plan, object{"from": "Musterstadt", "to": "Nürnberg", "truck": true})
	if !strings.Contains(a.routes.seen(), "driving-hgv") {
		t.Fatal("trucks need their own route")
	}

	a.fails(400, "Startadresse", "POST", plan, object{"from": "Nirgendwo", "to": "Nürnberg"})
	a.fails(400, "Zieladresse", "POST", plan, object{"from": "Nürnberg", "to": "Nirgendwo"})
	a.fails(400, "keine Straßenverbindung", "POST", plan, object{"from": "Nürnberg", "to": "Insel"})
	a.fails(400, "Start und Ziel", "POST", plan, object{"from": "", "to": "Nürnberg"})
	for status, part := range map[int]string{429: "Tageskontingent", 500: "antwortet nicht", 410: "antwortet nicht"} {
		a.routes.status = status
		a.fails(503, part, "POST", plan, drive)
	}
	a.routes.status = 0

	viewer := a
	viewer.role = "user"
	viewer.must(403, "POST", plan, drive)
	other := a
	other.tenantID = uuid.New()
	other.fails(409, "noch nicht eingerichtet", "POST", plan, drive)

	a.must(200, "DELETE", settings, nil)
	a.fails(409, "noch nicht eingerichtet", "POST", plan, drive)
}

func TestPostgresTourPrice(t *testing.T) {
	a := newAPI(t)
	van := a.must(201, "POST", "/vehicles", object{"name": "Sprinter", "km_rate_cents": 85}).(object)
	if van["km_rate_cents"] != 85.0 {
		t.Fatalf("vehicle: %v", van)
	}
	input := tour(van["id"], "2026-10-01T06:00:00Z", "2026-10-01T10:00:00Z")
	plain := a.must(201, "POST", "/transport-orders", input).(object)
	if plain["charge_cents"] != nil || plain["round_trip"] != true || plain["billable"] != true {
		t.Fatalf("a tour without distance has no price: %v", plain)
	}
	path := "/transport-orders/" + plain["id"].(string)

	input["distance_km"], input["km_rate_cents"], input["route_minutes"] = 45.34, 85, 42
	priced := a.must(200, "PUT", path, input).(object)
	// 2 × 45,3 km × 0,85 € = 77,01 €
	if priced["distance_km"] != 45.3 || priced["billed_km"] != 90.6 || priced["charge_cents"] != 7701.0 || priced["route_minutes"] != 42.0 {
		t.Fatalf("price: %v", priced)
	}
	// A new price of the vehicle does not change tours that are already priced.
	a.must(200, "PUT", "/vehicles/"+van["id"].(string), object{"name": "Sprinter", "km_rate_cents": 99})
	if again := a.must(200, "GET", path, nil).(object); again["charge_cents"] != 7701.0 {
		t.Fatalf("price moved: %v", again)
	}

	for _, wrong := range []object{{"distance_km": -1}, {"distance_km": 20001}, {"km_rate_cents": -5}, {"km_rate_cents": 100001}} {
		a.must(400, "PATCH", path+"/pricing", wrong)
	}
	a.must(400, "PATCH", path+"/pricing", object{"charge_cents": 1})
	driver := a
	driver.role = "user"
	driver.must(403, "PATCH", path+"/pricing", object{"distance_km": 1})
	other := a
	other.tenantID = uuid.New()
	other.must(404, "PATCH", path+"/pricing", object{"distance_km": 1})

	// The plan is locked after the departure, the price is not.
	a.must(200, "PATCH", path+"/status", object{"status": "loading"})
	a.must(200, "PATCH", path+"/status", object{"status": "in_transit"})
	a.must(409, "PUT", path, input)
	oneWay := a.must(200, "PATCH", path+"/pricing", object{"distance_km": 50, "km_rate_cents": 100, "round_trip": false}).(object)
	if oneWay["charge_cents"] != 5000.0 || oneWay["billed_km"] != 50.0 || oneWay["status"] != "in_transit" {
		t.Fatalf("one way: %v", oneWay)
	}
	free := a.must(200, "PATCH", path+"/pricing", object{"distance_km": 50, "km_rate_cents": 100, "billable": false}).(object)
	if free["charge_cents"] != nil || free["distance_km"] != 50.0 {
		t.Fatalf("not billed: %v", free)
	}

	cancelled := a.must(201, "POST", "/transport-orders", object{"scheduled_at": "2026-11-01T06:00:00Z", "arrival_at": "2026-11-01T10:00:00Z", "distance_km": 10, "km_rate_cents": 100}).(object)
	path = "/transport-orders/" + cancelled["id"].(string)
	if stopped := a.must(200, "PATCH", path+"/status", object{"status": "cancelled"}).(object); stopped["charge_cents"] != nil {
		t.Fatalf("a cancelled tour is never billed: %v", stopped)
	}
	a.must(409, "PATCH", path+"/pricing", object{"distance_km": 1})
}

const serviceKey = "test-only-credential-with-32-chars!!"

func TestPostgresShopDistance(t *testing.T) {
	a := newAPI(t)
	ask := func(key, to string) (int, string) {
		body, _ := json.Marshal(object{"tenant_id": a.tenantID, "from": "Weg 1, 12345 Ort, Deutschland", "to": to})
		req := httptest.NewRequest("POST", "/internal/v1/shop/distance", strings.NewReader(string(body)))
		req.Header.Set("X-Service-Credential", key)
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	if code, _ := ask("", "54321 Stadt"); code != 401 {
		t.Fatalf("without credential: %d", code)
	}
	if code, answer := ask(serviceKey, "54321 Stadt"); code != 409 || a.routes.seen() != "" {
		t.Fatalf("without route key: %d %s", code, answer)
	}
	a.must(200, "PUT", "/transport-orders/route-settings", object{"key": routeKey})
	code, answer := ask(serviceKey, "54321 Stadt, Deutschland")
	if code != 200 || !strings.Contains(answer, `"distance_km":45.3`) || strings.Contains(answer, "Stadt") || strings.Contains(answer, routeKey) {
		t.Fatalf("%d %s", code, answer)
	}
	if code, _ := ask(serviceKey, "Nirgendwo"); code != 400 {
		t.Fatalf("unknown place: %d", code)
	}
}
