package references

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

func serve(t *testing.T, status int, body string) (*Client, *http.Request) {
	t.Helper()
	seen := &http.Request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewClient(server.URL+"/", server.URL), seen
}

func TestReferencesBelongToTenant(t *testing.T) {
	tenant, id, ctx := uuid.New(), uuid.New(), context.Background()
	body := `{"data":{"id":"` + id.String() + `","tenant_id":"` + tenant.String() + `","quantity_total":7}}`
	client, seen := serve(t, 200, body)
	if equipment, err := client.Equipment(ctx, "Bearer x", tenant, id); err != nil || equipment.Quantity != 7 {
		t.Errorf("Gerät %+v, %v", equipment, err)
	}
	if seen.URL.Path != "/api/v1/equipment/"+id.String() || seen.Header.Get("Authorization") != "Bearer x" {
		t.Errorf("Anfrage %s", seen.URL.Path)
	}
	if _, err := client.Equipment(ctx, "", uuid.New(), id); !errors.Is(err, domain.ErrEquipmentNotFound) {
		t.Errorf("fremdes Gerät: %v", err)
	}
	if err := client.Member(ctx, "", tenant, id); err != nil {
		t.Error(err)
	}
	if err := client.Member(ctx, "", tenant, uuid.New()); !errors.Is(err, domain.ErrCrewNotFound) {
		t.Errorf("andere Person: %v", err)
	}
}

func TestPlaceHoldErrors(t *testing.T) {
	envelope := `{"data":null,"error":{"code":"X","message":"Nur 1 Stück frei"}}`
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"gesetzt", 200, `{"data":{}}`, nil},
		{"angelegt", 201, `{"data":{}}`, nil},
		{"ohne Inhalt", 204, "", nil},
		{"unbekanntes Gerät", 404, envelope, domain.ErrEquipmentNotFound},
		{"Inventar ohne Sperren", 404, "404 page not found", domain.ErrInventoryUnavailable},
		{"Fehler", 500, envelope, domain.ErrInventoryUnavailable},
		{"Anmeldung", 401, envelope, apperrors.ErrUnauthorized},
		{"Recht", 403, envelope, apperrors.ErrForbidden},
		{"Umleitung", 302, "", domain.ErrInventoryUnavailable},
		{"fremde Antwort", 200, "<html>", domain.ErrInventoryUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client, _ := serve(t, c.status, c.body)
			if err := client.PlaceHold(context.Background(), "", domain.Hold{}); !errors.Is(err, c.want) {
				t.Errorf("%v statt %v", err, c.want)
			}
		})
	}
	client, _ := serve(t, 409, envelope)
	if err := client.PlaceHold(context.Background(), "", domain.Hold{}); err == nil || err.Error() != domain.HoldRejected("Nur 1 Stück frei").Error() {
		t.Errorf("Begründung fehlt: %v", err)
	}
}

func TestReleaseTreatsMissingHoldAsDone(t *testing.T) {
	client, _ := serve(t, 404, `{"data":null,"error":{"code":"NOT_FOUND","message":"x"}}`)
	if err := client.ReleaseHold(context.Background(), "", uuid.New(), uuid.New()); err != nil {
		t.Error(err)
	}
	client, _ = serve(t, 404, "404 page not found")
	if err := client.ReleaseHold(context.Background(), "", uuid.New(), uuid.New()); !errors.Is(err, domain.ErrInventoryUnavailable) {
		t.Errorf("fehlende Adresse: %v", err)
	}
}

func TestTimeoutAndUnreachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	client := NewClient(server.URL, server.URL)
	if _, err := client.ListHolds(ctx, "", uuid.New()); !errors.Is(err, domain.ErrInventoryUnavailable) {
		t.Errorf("Zeitüberschreitung: %v", err)
	}
	server.CloseClientConnections()
	server.Close()
	if err := client.PlaceHold(context.Background(), "", domain.Hold{}); !errors.Is(err, domain.ErrInventoryUnavailable) {
		t.Errorf("nicht erreichbar: %v", err)
	}
	if err := client.Member(context.Background(), "", uuid.New(), uuid.New()); !errors.Is(err, domain.ErrCrewUnavailable) {
		t.Errorf("Crew nicht erreichbar: %v", err)
	}
}

func TestListAllHoldsReadsEveryPageOrFails(t *testing.T) {
	const devices = 101
	total := func(page int) int { return devices }
	row := func(int) string {
		return `{"id":"` + uuid.NewString() + `","holds":[{"reference_id":"` + uuid.NewString() + `","source":"repair","quantity":2,"reason":"x"}]}`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, _ := strconv.Atoi(query.Get("page"))
		if query.Get("held") != "true" || query.Get("per_page") != "100" {
			t.Errorf("Anfrage %s", r.URL)
		}
		rows := []string{}
		for i := (page - 1) * 100; i < min(page*100, devices); i++ {
			rows = append(rows, row(i))
		}
		_, _ = fmt.Fprintf(w, `{"data":[%s],"meta":{"total":%d}}`, strings.Join(rows, ","), total(page))
	}))
	defer server.Close()
	client := NewClient(server.URL, server.URL)
	list := func() ([]domain.Hold, error) { return client.ListAllHolds(context.Background(), "") }

	if holds, err := list(); err != nil || len(holds) != devices || holds[0].Quantity != 2 {
		t.Errorf("%d Sperren, %v", len(holds), err)
	}
	total = func(page int) int { return devices + 1 - page }
	if _, err := list(); !errors.Is(err, domain.ErrInventoryUnavailable) {
		t.Errorf("Änderung beim Blättern: %v", err)
	}
	total = func(int) int { return devices }
	row = func(int) string { return `{"id":"` + uuid.NewString() + `"}` }
	if _, err := list(); !errors.Is(err, domain.ErrInventoryUnavailable) {
		t.Errorf("Inventar ohne Sperren: %v", err)
	}
	empty, _ := serve(t, 200, `{"data":[],"meta":{"page":1}}`)
	if holds, err := empty.ListAllHolds(context.Background(), ""); err != nil || len(holds) != 0 {
		t.Errorf("leer: %v, %v", holds, err)
	}
}
