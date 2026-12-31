package clients

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func TestCustomerDiscount(t *testing.T) {
	tenant, customer := uuid.New(), uuid.New()
	body := func(id, owner uuid.UUID, discount string) string {
		return `{"data":{"id":"` + id.String() + `","tenant_id":"` + owner.String() + `","discount_bp":` + discount + `}}`
	}
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		discount int64
		want     int
	}{
		{"Rabatt", 200, body(customer, tenant, "1250"), 1250, 0},
		{"anderer Mandant", 200, body(customer, uuid.New(), "1250"), 0, 404},
		{"anderer Kunde", 200, body(uuid.New(), tenant, "1250"), 0, 404},
		{"unbekannt", 404, `{}`, 0, 404},
		{"keine Berechtigung", 403, `{}`, 0, 403},
		{"Störung", 500, `{}`, 0, 503},
		{"Weiterleitung", 302, ``, 0, 503},
		{"unlesbar", 200, `<html>`, 0, 503},
		{"unmöglicher Rabatt", 200, body(customer, tenant, "10001"), 0, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer x" || r.URL.Path != "/api/v1/customers/"+customer.String() {
					t.Errorf("Anfrage %s", r.URL)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			discount, err := NewCustomerClient(server.URL+"/").CustomerDiscount(context.Background(), "Bearer x", tenant, customer)
			status := 0
			var app *apperrors.AppError
			if errors.As(err, &app) {
				status = app.HTTPStatus
			}
			if discount != tc.discount || status != tc.want || (err != nil) != (tc.want != 0) {
				t.Errorf("%d %v", discount, err)
			}
		})
	}
	_, err := NewCustomerClient("http://127.0.0.1:1").CustomerDiscount(context.Background(), "", tenant, customer)
	if err == nil || !strings.Contains(err.Error(), "nicht erreichbar") {
		t.Errorf("Dienst aus: %v", err)
	}
}
