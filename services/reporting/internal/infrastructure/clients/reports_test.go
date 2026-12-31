package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestReportSourcesUseTheirServices(t *testing.T) {
	seen := map[string]int{}
	many := make([]map[string]any, customersPerPage)
	for i := range many {
		many[i] = map[string]any{"id": uuid.New(), "company_name": fmt.Sprint("Kunde ", i)}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer x" {
			t.Error("Token fehlt")
		}
		seen[r.URL.String()]++
		var data any = []any{}
		switch r.URL.String() {
		case "/api/v1/customers?page=1&per_page=100&archived=false":
			data = many
		case "/api/v1/customers?page=2&per_page=100&archived=false", "/api/v1/customers?page=1&per_page=100&archived=true":
			data = []any{map[string]any{"id": uuid.New(), "company_name": "Letzter"}}
		case "/api/v1/invoices/report/equipment?from=2026-01-01&to=2026-01-31":
			data = map[string]any{"linked": true, "rows": []any{}}
		case "/api/v1/projects/overview":
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()
	source, ctx := NewMetrics(URLs{server.URL, server.URL, server.URL, server.URL, server.URL}), context.Background()
	names, err := source.CustomerNames(ctx, "Bearer x")
	if err != nil || len(names) != customersPerPage+2 {
		t.Fatalf("%d Kunden, %v", len(names), err)
	}
	from, to := "2026-01-01", "2026-01-31"
	if _, err := source.CustomerRevenue(ctx, "Bearer x", from, to); err != nil {
		t.Error(err)
	}
	if _, err := source.ProjectBilling(ctx, "Bearer x"); err != nil {
		t.Error(err)
	}
	if revenue, err := source.EquipmentRevenue(ctx, "Bearer x", from, to); err != nil || !revenue.Linked {
		t.Error(revenue, err)
	}
	if _, err := source.EquipmentUsage(ctx, "Bearer x", from, to); err != nil {
		t.Error(err)
	}
	if _, err := source.Outstanding(ctx, "Bearer x"); err != nil {
		t.Error(err)
	}
	if _, err := source.RepairCosts(ctx, "Bearer x", from, to); err != nil {
		t.Error(err)
	}
	if _, err := source.Projects(ctx, "Bearer x"); err == nil {
		t.Error("ausgefallener Dienst muss ein Fehler sein")
	}
	for _, path := range []string{"/api/v1/invoices/report/customers?from=2026-01-01&to=2026-01-31", "/api/v1/invoices/report/projects",
		"/api/v1/rental/report/equipment?from=2026-01-01&to=2026-01-31", "/api/v1/rental/report/outstanding", "/api/v1/maintenance-tasks/report?from=2026-01-01&to=2026-01-31"} {
		if seen[path] != 1 {
			t.Errorf("%s nicht aufgerufen: %v", path, seen)
		}
	}
}
