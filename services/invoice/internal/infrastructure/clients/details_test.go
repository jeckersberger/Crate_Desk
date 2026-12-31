package clients

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestDetailsReadOtherServices(t *testing.T) {
	project, packlist, foreign, speaker, mixer := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	answers := map[string]string{
		"/api/v1/auth/me":                       `{"data":{"first_name":"Lena","last_name":"Beispiel","phone":"1","email":"lena@example.com"}}`,
		"/api/v1/projects/" + project.String():  `{"data":{"name":"Fest","project_number":"P-1","venue_name":"Halle","venue_address":"Platz 1","start_date":"2026-05-01T00:00:00Z","end_date":"2026-05-03T00:00:00Z"}}`,
		"/api/v1/customers/" + foreign.String(): `{"data":{"company_name":"Kunde","customer_number":"K-1","shipping_address_street":"Weg 1","shipping_address_zip":"12345","shipping_address_city":"Ort"}}`,
		"/api/v1/equipment/" + speaker.String(): `{"data":{"name":"Lautsprecher","serial_number":"SN-2"}}`,
		"/api/v1/equipment/" + mixer.String():   `{"data":{"name":"Akku","serial_number":""}}`,
		"/api/v1/rental/projects/" + project.String() + "/equipment": fmt.Sprintf(
			`{"data":[{"equipment_id":%q,"quantity":2,"checked_out":2,"returned":1,"outstanding":1,"status":"active"},{"equipment_id":%q,"quantity":9,"status":"released"}]}`, speaker, mixer),
		"/api/v1/packlists/" + packlist.String(): fmt.Sprintf(`{"data":{"project_id":%q}}`, project),
		"/api/v1/packlists/" + packlist.String() + "/items": fmt.Sprintf(
			`{"data":[{"equipment_id":%q,"quantity_planned":1,"quantity_packed":1},{"equipment_id":%q,"quantity_planned":3,"quantity_checked_out":3,"quantity_returned":1,"quantity_damaged":1,"outstanding":1}]}`, speaker, mixer),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer x" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/tenants/current/logo" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		answer, ok := answers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer server.Close()
	ctx, d := context.Background(), NewDetails(server.URL, server.URL, server.URL, server.URL)
	if logo, err := d.Logo(ctx, "Bearer x"); err != nil || logo != nil {
		t.Errorf("ohne Logo: %v %v", logo, err)
	}
	if _, err := d.Logo(ctx, ""); err == nil {
		t.Error("abgelehnte Anfrage muss ein Fehler sein, nicht „kein Logo“")
	}
	if me, err := d.Me(ctx, "Bearer x"); err != nil || me.Name != "Lena Beispiel" {
		t.Errorf("%+v %v", me, err)
	}
	if p, err := d.Project(ctx, "Bearer x", project); err != nil || p.Start != "2026-05-01" || p.End != "2026-05-03" || p.Venue != "Halle\nPlatz 1" {
		t.Errorf("%+v %v", p, err)
	}
	answers["/api/v1/projects/"+speaker.String()] = `{"data":{"name":"Fest","start_date":"2026-05-01T00:00:00Z","end_date":"2026-05-03T00:00:00Z","end_at":"2026-05-03T10:30:00Z"}}`
	if p, err := d.Project(ctx, "Bearer x", speaker); err != nil || p.Start != "2026-05-01" || p.End != "2026-05-03T12:30" {
		t.Errorf("Uhrzeit: %+v %v", p, err)
	}
	if p, err := d.Project(ctx, "Bearer x", foreign); err != nil || p != nil {
		t.Errorf("unbekanntes Projekt: %+v %v", p, err)
	}
	if c, err := d.Customer(ctx, "Bearer x", foreign); err != nil || c.DeliveryAddress != "Weg 1\n12345 Ort" || c.BillingAddress != "" {
		t.Errorf("%+v %v", c, err)
	}
	all, err := d.Devices(ctx, "Bearer x", project, nil)
	if err != nil || len(all) != 1 || all[0].Serial != "SN-2" || all[0].Issued != 2 || all[0].Open != 1 {
		t.Errorf("Projekt: %+v %v", all, err)
	}
	packed, err := d.Devices(ctx, "Bearer x", project, &packlist)
	if err != nil || len(packed) != 2 || packed[0].Name != "Akku" || packed[0].Damaged != 1 || packed[1].Packed != 1 {
		t.Errorf("Packliste: %+v %v", packed, err)
	}
	if _, err := d.Devices(ctx, "Bearer x", foreign, &packlist); err == nil || !strings.Contains(err.Error(), "Packliste") {
		t.Errorf("fremde Packliste: %v", err)
	}
}
