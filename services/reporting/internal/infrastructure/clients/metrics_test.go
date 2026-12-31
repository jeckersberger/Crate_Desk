package clients

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCollect(t *testing.T) {
	broken := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer x" || r.URL.Path == broken {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		body := `{"data":[],"meta":{"page":1,"per_page":1}}`
		switch r.URL.Path + "?" + r.URL.Query().Get("status") {
		case "/api/v1/equipment?checked_out":
			body = `{"data":[{}],"meta":{"page":1,"per_page":1,"total":3}}`
		case "/api/v1/projects?active":
			body = `{"data":[{}],"meta":{"page":1,"per_page":1,"total":2}}`
		case "/api/v1/customers?":
			body = `{"data":[{}],"meta":{"page":1,"per_page":1,"total":9}}`
		case "/api/v1/invoices/stats?":
			if r.URL.Query().Get("from") != "2026-01-01" || r.URL.Query().Get("to") != "2026-01-31" {
				t.Errorf("Zeitraum: %s", r.URL.RawQuery)
			}
			body = `{"data":{"invoiced_net":100,"open_amount":50,"overdue_amount":20,"months":[]}}`
		}
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	source := NewMetrics(URLs{server.URL, server.URL, server.URL, server.URL, server.URL})
	m, err := source.Collect(context.Background(), "Bearer x", "2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if m.EquipmentStatus["checked_out"] != 3 || m.EquipmentStatus["available"] != 0 || m.ProjectStatus["active"] != 2 || m.CustomerCount != 9 || m.Invoices.OpenAmount != 50 {
		t.Fatalf("%+v", m)
	}
	broken = "/api/v1/customers"
	if _, err := source.Collect(context.Background(), "Bearer x", "2026-01-01", "2026-01-31"); err == nil {
		t.Fatal("fehlende Quelle muss ein Fehler sein")
	}
}
