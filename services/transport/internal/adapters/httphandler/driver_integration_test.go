package httphandler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeCrew answers like the crew service and is asked through the real client.
type fakeCrew struct {
	*httptest.Server
	mu      sync.Mutex
	members map[string]object
	down    bool
}

func newFakeCrew(t *testing.T) *fakeCrew {
	crew := &fakeCrew{members: map[string]object{}}
	crew.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crew.mu.Lock()
		defer crew.mu.Unlock()
		member := crew.members[strings.TrimPrefix(r.URL.Path, "/api/v1/crew/")]
		switch {
		case crew.down:
			w.WriteHeader(http.StatusBadGateway)
		case !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "):
			w.WriteHeader(http.StatusUnauthorized)
		case member == nil:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(object{"data": nil, "error": object{"message": "not found"}})
		default:
			_ = json.NewEncoder(w).Encode(object{"data": member, "error": nil})
		}
	}))
	t.Cleanup(crew.Close)
	return crew
}

func (c *fakeCrew) member(tenantID uuid.UUID, account interface{}) string {
	id := uuid.NewString()
	c.set(id, object{"id": id, "tenant_id": tenantID, "user_id": account, "is_active": true})
	return id
}

func (c *fakeCrew) set(id string, member object) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.members[id] = member
}

func (a api) as(role string, userID uuid.UUID) api {
	a.role, a.userID = role, userID
	return a
}

func plan(vehicle, driver interface{}, start time.Time) object {
	return object{"vehicle_id": vehicle, "driver_id": driver, "scheduled_at": start.UTC().Format(time.RFC3339), "arrival_at": start.Add(time.Hour).UTC().Format(time.RFC3339)}
}

func TestIntegration_DriverRunsOnlyOwnTour(t *testing.T) {
	a := newAPI(t)
	account, now := uuid.New(), time.Now()
	driver, vehicle := a.crew.member(a.tenantID, account), a.vehicle("Sprinter")
	created := a.must(201, "POST", "/transport-orders", plan(vehicle, driver, now)).(object)
	if created["driver_user_id"] != account.String() {
		t.Fatalf("account must come from the crew service: %v", created)
	}
	own := "/transport-orders/" + created["id"].(string)
	foreign := "/transport-orders/" + a.must(201, "POST", "/transport-orders",
		plan(a.vehicle("LKW"), a.crew.member(a.tenantID, uuid.New()), now)).(object)["id"].(string)
	me, viewer, stranger, otherTenant := a.as("user", account), a.as("viewer", account), a.as("user", uuid.New()), a.as("user", account)
	otherTenant.tenantID = uuid.New()

	// Planning, load, costs, cancelling and resetting stay with the planners.
	me.must(403, "PUT", own, plan(vehicle, driver, now))
	me.must(403, "POST", "/transport-orders", plan(nil, driver, now))
	me.must(403, "POST", own+"/items", object{"equipment_id": uuid.New()})
	me.must(403, "POST", own+"/items/import", object{"items": []object{{"equipment_id": uuid.New()}}})
	me.must(403, "POST", own+"/costs", object{"cost_type": "fuel", "amount_cents": 100})
	me.must(403, "PATCH", own+"/status", object{"status": "cancelled"})
	proof := object{"recipient_name": "Kim", "delivered_at": now.UTC().Format(time.RFC3339), "signature": signature(t), "km_end": 120}
	calls := []struct {
		method, path string
		body         interface{}
	}{
		{"PATCH", "/status", object{"status": "loading"}}, {"PATCH", "/complete", nil}, {"PATCH", "/mileage", object{"km_start": 1}},
		{"POST", "/events", object{"note": "Hallo"}}, {"POST", "/delivery-proof", proof},
	}
	for _, c := range calls {
		me.must(403, c.method, foreign+c.path, c.body)
		stranger.must(403, c.method, own+c.path, c.body)
		viewer.must(403, c.method, own+c.path, c.body)
		otherTenant.must(404, c.method, own+c.path, c.body)
	}

	me.must(200, "PATCH", own+"/status", object{"status": "loading"})
	me.must(403, "PATCH", own+"/status", object{"status": "planned"})
	me.must(403, "PATCH", own+"/status", object{"status": "cancelled"})
	me.must(200, "PATCH", own+"/status", object{"status": "in_transit", "km_start": 100})
	me.must(200, "PATCH", own+"/mileage", object{"km_start": 90})
	me.must(201, "POST", own+"/events", object{"note": "Stau"})
	me.must(201, "POST", own+"/delivery-proof", proof)
	me.must(200, "PATCH", own+"/status", object{"status": "completed"})
	done := a.must(200, "GET", own, nil).(object)
	if done["status"] != "completed" || done["km_start"] != 90.0 || done["km_end"] != 120.0 || done["driver_user_id"] != account.String() {
		t.Fatalf("finished by the driver: %v", done)
	}
	if order := a.must(200, "GET", foreign, nil).(object); order["status"] != "planned" {
		t.Fatalf("foreign tour changed: %v", order)
	}
	if n := len(a.must(200, "GET", foreign+"/events", nil).([]interface{})); n != 1 {
		t.Fatalf("rejected calls must not be logged: %d", n)
	}

	mine := me.must(200, "GET", "/transport-orders?driver=me", nil).([]interface{})
	if len(mine) != 1 || mine[0].(object)["id"] != created["id"] {
		t.Fatalf("own tours: %v", mine)
	}
	if n := len(otherTenant.must(200, "GET", "/transport-orders?driver=me", nil).([]interface{})); n != 0 {
		t.Fatalf("tours of another tenant: %d", n)
	}
	me.must(400, "GET", "/transport-orders?driver="+uuid.NewString(), nil)
}

func TestIntegration_DriverAccountLookup(t *testing.T) {
	a := newAPI(t)
	first, second, now := uuid.New(), uuid.New(), time.Now()
	driver, vehicle := a.crew.member(a.tenantID, first), a.vehicle("Sprinter")
	body := plan(vehicle, driver, now)

	// The caller can never name the account itself.
	forged := plan(vehicle, driver, now)
	forged["driver_user_id"] = second
	a.must(400, "POST", "/transport-orders", forged)
	a.must(400, "POST", "/transport-orders", plan(vehicle, uuid.NewString(), now))
	a.must(400, "POST", "/transport-orders", plan(vehicle, a.crew.member(uuid.New(), first), now))

	path := "/transport-orders/" + a.must(201, "POST", "/transport-orders", body).(object)["id"].(string)
	a.must(400, "PUT", path, forged)
	link := func(account interface{}, active bool) {
		a.crew.set(driver, object{"id": driver, "tenant_id": a.tenantID, "user_id": account, "is_active": active})
	}
	stored := func(want interface{}) {
		t.Helper()
		if got := a.must(200, "GET", path, nil).(object)["driver_user_id"]; got != want {
			t.Fatalf("driver_user_id %v, want %v", got, want)
		}
	}
	// A new link takes effect when the tour is saved again, not before.
	link(second, true)
	a.must(200, "PATCH", path+"/status", object{"status": "loading"})
	stored(first.String())
	a.must(200, "PUT", path, body)
	stored(second.String())
	a.as("user", first).must(403, "POST", path+"/events", object{"note": "alt"})
	a.as("user", second).must(201, "POST", path+"/events", object{"note": "neu"})
	link(second, false)
	a.must(200, "PUT", path, body)
	stored(nil)
	link(nil, true)
	a.must(200, "PUT", path, body)
	stored(nil)

	// Without an answer of the crew service nothing is saved.
	link(first, true)
	a.crew.mu.Lock()
	a.crew.down = true
	a.crew.mu.Unlock()
	if code, _, message := a.call("PUT", path, body); code != 503 || !strings.Contains(message, "Fahrer") {
		t.Fatalf("crew service down: %d %s", code, message)
	}
	a.must(503, "POST", "/transport-orders", plan(nil, driver, now))
	stored(nil)
	a.must(200, "PUT", path, plan(vehicle, nil, now))
}

func TestIntegration_ImportDeductsOtherTours(t *testing.T) {
	a := newAPI(t)
	project, box, cable, lamp := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	newTour := func(kind string, project interface{}) string {
		body := plan(nil, nil, time.Now())
		body["type"], body["project_id"] = kind, project
		return "/transport-orders/" + a.must(201, "POST", "/transport-orders", body).(object)["id"].(string)
	}
	load := func(boxes, cables int) object {
		return object{"items": []object{{"equipment_id": box, "equipment_name": "Box", "quantity": boxes}, {"equipment_id": cable, "equipment_name": "Kabel", "quantity": cables}}}
	}
	quantities := func(path string) map[string]interface{} {
		found := map[string]interface{}{}
		for _, item := range a.must(200, "GET", path+"/items", nil).([]interface{}) {
			found[item.(object)["equipment_id"].(string)] = item.(object)["quantity"]
		}
		return found
	}
	first, cancelled := newTour("delivery", project), newTour("delivery", project)
	a.must(200, "POST", first+"/items/import", load(2, 5))
	a.must(201, "POST", cancelled+"/items", object{"equipment_id": box, "quantity": 9})
	a.must(200, "PATCH", cancelled+"/status", object{"status": "cancelled"})
	// Neither the other direction, another project nor another tenant counts.
	pickup, foreign, loose := newTour("pickup", project), newTour("delivery", uuid.NewString()), newTour("delivery", nil)
	for _, path := range []string{pickup, foreign, loose} {
		result := a.must(200, "POST", path+"/items/import", load(1, 1)).(object)
		if len(result["elsewhere"].([]interface{})) != 0 || len(result["added"].([]interface{})) != 2 {
			t.Fatalf("nothing to deduct: %v", result)
		}
	}
	other := a
	other.tenantID = uuid.New()
	otherBody := plan(nil, nil, time.Now())
	otherBody["project_id"] = project
	otherPath := "/transport-orders/" + other.must(201, "POST", "/transport-orders", otherBody).(object)["id"].(string)
	if result := other.must(200, "POST", otherPath+"/items/import", load(1, 1)).(object); len(result["elsewhere"].([]interface{})) != 0 {
		t.Fatalf("other tenant: %v", result)
	}

	second := newTour("delivery", project)
	wanted := load(3, 5)
	wanted["items"] = append(wanted["items"].([]object), object{"equipment_id": lamp, "quantity": 1})
	result := a.must(200, "POST", second+"/items/import", wanted).(object)
	elsewhere := result["elsewhere"].([]interface{})
	if len(elsewhere) != 2 || len(result["added"].([]interface{})) != 2 {
		t.Fatalf("deduction: %v", result)
	}
	if item := elsewhere[0].(object); item["equipment_name"] != "Box" || item["wanted"] != 3.0 || item["loaded"] != 2.0 || item["remaining"] != 1.0 {
		t.Fatalf("partly loaded: %v", item)
	}
	if got := quantities(second); len(got) != 2 || got[box] != 1.0 || got[lamp] != 1.0 {
		t.Fatalf("load of the second tour: %v", got)
	}

	// Simultaneous imports into two tours never load a piece twice.
	project = uuid.NewString()
	paths := []string{newTour("delivery", project), newTour("delivery", project), newTour("delivery", project)}
	done := make(chan int, len(paths))
	for _, path := range paths {
		go func() {
			code, _, _ := a.call("POST", path+"/items/import", load(4, 4))
			done <- code
		}()
	}
	total := 0.0
	for range paths {
		if code := <-done; code != 200 {
			t.Fatalf("status %d", code)
		}
	}
	for _, path := range paths {
		if quantity, ok := quantities(path)[box].(float64); ok {
			total += quantity
		}
	}
	if total != 4 {
		t.Fatalf("boxes on all tours: %v, want 4", total)
	}
}
