package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

var migrationsDir = filepath.Join("..", "..", "..", "migrations")

// testPool opens a pool on a throwaway schema. Migrations are not yet applied.
func testPool(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"federation_" + uuid.New().String()[:8]}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return ctx, pool
}

func TestSubRentalLifecycleAndTenantIsolation(t *testing.T) {
	ctx, pool := testPool(t)
	for range 2 { // applying again must be a no-op
		if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
			t.Fatal(err)
		}
	}
	partners, requests := NewPartnerRepo(pool), NewRequestRepo(pool)
	tenant, foreign, project := uuid.New(), uuid.New(), uuid.New()
	actor := domain.Actor{ID: uuid.New(), Name: "lager@example.invalid"}

	partner := &domain.FederationPartner{ID: uuid.New(), TenantID: tenant, PartnerName: "Lichtverleih Süd", ContactName: "Frau Beispiel", Email: "info@example.invalid", Phone: "+49 000 0", Address: "Musterweg 1", Status: "active"}
	if err := partners.Create(ctx, partner); err != nil {
		t.Fatal(err)
	}
	partner.Phone, partner.PartnerURL = "+49 000 1", "https://example.invalid"
	if err := partners.Update(ctx, partner); err != nil {
		t.Fatal(err)
	}
	got, err := partners.GetByID(ctx, partner.ID, tenant)
	if err != nil || got.Phone != "+49 000 1" || got.PartnerName != "Lichtverleih Süd" || got.PartnerURL == "" || got.Address != "Musterweg 1" {
		t.Fatalf("partner %+v, %v", got, err)
	}
	if _, err = partners.GetByID(ctx, partner.ID, foreign); !errors.Is(err, domain.ErrPartnerNotFound) {
		t.Fatalf("foreign tenant read partner: %v", err)
	}
	stolen := *partner
	stolen.TenantID = foreign
	if err = partners.Update(ctx, &stolen); !errors.Is(err, domain.ErrPartnerNotFound) {
		t.Fatalf("foreign tenant updated partner: %v", err)
	}

	cost := int64(3_000_000_000) // more than 32 bit
	request := &domain.FederationRequest{ID: uuid.New(), TenantID: tenant, PartnerID: &partner.ID, ItemDescription: "Traverse 3 m", Quantity: 12, EquipmentID: &foreign, ProjectID: &project, ProjectName: "Stadtfest", Status: "pending", StartDate: "2027-03-28", EndDate: "2027-03-30", RequestedBy: &actor.ID}
	if err = requests.Create(ctx, request, &domain.RequestEvent{ID: uuid.New(), ToStatus: "pending", ActorID: actor.ID, ActorName: actor.Name}); err != nil {
		t.Fatal(err)
	}
	stored, err := requests.GetByID(ctx, request.ID, tenant)
	if err != nil || stored.TotalCost != nil || stored.StartDate != "2027-03-28" || stored.EndDate != "2027-03-30" || stored.PartnerName != partner.PartnerName || stored.Revision != 1 || len(stored.Events) != 1 || stored.EquipmentID == nil || *stored.EquipmentID != foreign {
		t.Fatalf("stored %+v, %v", stored, err)
	}
	stored.TotalCost, stored.EquipmentID = &cost, &project
	if err = requests.Update(ctx, stored, nil); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"approved", "received", "returned"} {
		current, err := requests.GetByID(ctx, request.ID, tenant)
		if err != nil {
			t.Fatal(err)
		}
		event, err := current.Transition(status, "", actor)
		if err != nil {
			t.Fatal(err)
		}
		if err = requests.Update(ctx, current, event); err != nil {
			t.Fatal(err)
		}
	}
	final, err := requests.GetByID(ctx, request.ID, tenant)
	if err != nil || *final.EquipmentID != project || final.Status != "returned" || *final.TotalCost != cost || final.Revision != 5 || len(final.Events) != 4 || final.Events[3].FromStatus != "received" {
		t.Fatalf("final %+v, %v", final, err)
	}

	if _, err = requests.GetByID(ctx, request.ID, foreign); !errors.Is(err, domain.ErrRequestNotFound) {
		t.Fatalf("foreign tenant read sub-rental: %v", err)
	}
	hijacked := *final
	hijacked.TenantID = foreign
	if err = requests.Update(ctx, &hijacked, nil); !errors.Is(err, domain.ErrRevisionConflict) {
		t.Fatalf("foreign tenant updated sub-rental: %v", err)
	}
	status := "returned"
	for _, tt := range []struct {
		tenant uuid.UUID
		filter domain.RequestFilter
		want   int64
	}{
		{tenant, domain.RequestFilter{ProjectID: &project, Status: &status, PartnerID: &partner.ID}, 1},
		{tenant, domain.RequestFilter{ProjectID: &foreign}, 0},
		{foreign, domain.RequestFilter{}, 0},
	} {
		tt.filter.Page, tt.filter.PerPage = 1, 20
		items, total, err := requests.List(ctx, tt.tenant, tt.filter)
		if err != nil || total != tt.want || int64(len(items)) != tt.want {
			t.Fatalf("list %+v: %d items, total %d, %v", tt.filter, len(items), total, err)
		}
	}
	if items, total, err := partners.List(ctx, foreign, domain.PartnerFilter{Page: 1, PerPage: 20}); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("foreign tenant lists partners: %d %v", total, err)
	}
}

func TestConcurrentStatusChangeIsAcceptedOnce(t *testing.T) {
	ctx, pool := testPool(t)
	if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	requests, tenant, actor := NewRequestRepo(pool), uuid.New(), domain.Actor{ID: uuid.New()}
	request := &domain.FederationRequest{ID: uuid.New(), TenantID: tenant, ItemDescription: "Pult", Quantity: 1, Status: "pending", StartDate: "2027-01-01", EndDate: "2027-01-02"}
	if err := requests.Create(ctx, request, &domain.RequestEvent{ID: uuid.New(), ToStatus: "pending", ActorID: actor.ID}); err != nil {
		t.Fatal(err)
	}
	// Everybody reads the same state before the first write happens.
	type change struct {
		request *domain.FederationRequest
		event   *domain.RequestEvent
	}
	var changes []change
	for range 6 {
		current, err := requests.GetByID(ctx, request.ID, tenant)
		if err != nil {
			t.Fatal(err)
		}
		event, err := current.Transition("canceled", "", actor)
		if err != nil {
			t.Fatal(err)
		}
		changes = append(changes, change{current, event})
	}
	results := make(chan error, len(changes))
	var workers sync.WaitGroup
	for _, c := range changes {
		workers.Add(1)
		go func() { defer workers.Done(); results <- requests.Update(ctx, c.request, c.event) }()
	}
	workers.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, domain.ErrRevisionConflict) {
			t.Fatal(err)
		}
	}
	final, err := requests.GetByID(ctx, request.ID, tenant)
	if err != nil || accepted != 1 || len(final.Events) != 2 {
		t.Fatalf("accepted %d, events %d, %v", accepted, len(final.Events), err)
	}
}

// Data written by the first schema version must survive the upgrade.
func TestMigrationKeepsExistingRows(t *testing.T) {
	ctx, pool := testPool(t)
	initial, err := os.ReadFile(filepath.Join(migrationsDir, "001_initial.sql"))
	if err != nil {
		t.Fatal(err)
	}
	old := t.TempDir()
	if err = os.WriteFile(filepath.Join(old, "001_initial.sql"), initial, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = database.RunMigrations(ctx, pool, old); err != nil {
		t.Fatal(err)
	}
	tenant, partner, request := uuid.New(), uuid.New(), uuid.New()
	if _, err = pool.Exec(ctx, `INSERT INTO federation_partners (id, tenant_id, partner_name) VALUES ($1, $2, 'Altpartner')`, partner, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO federation_requests (id, tenant_id, partner_id, total_cost) VALUES ($1, $2, $3, 4500)`, request, tenant, partner); err != nil {
		t.Fatal(err)
	}
	if err = database.RunMigrations(ctx, pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	p, err := NewPartnerRepo(pool).GetByID(ctx, partner, tenant)
	if err != nil || p.Status != "active" || p.PartnerName != "Altpartner" {
		t.Fatalf("partner %+v, %v", p, err)
	}
	r, err := NewRequestRepo(pool).GetByID(ctx, request, tenant)
	if err != nil || r.Status != "pending" || r.TotalCost == nil || *r.TotalCost != 4500 || r.StartDate != "" || r.Quantity != 1 {
		t.Fatalf("request %+v, %v", r, err)
	}
}
