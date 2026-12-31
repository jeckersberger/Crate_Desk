package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

func warehousePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "warehouse_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	return pool
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlacesKnowTheirWarehouse(t *testing.T) {
	ctx, pool := context.Background(), warehousePool(t)
	tenant, foreign := uuid.New(), uuid.New()
	warehouses, zones, racks, places := NewWarehouseRepo(pool), NewZoneRepo(pool), NewRackRepo(pool), NewLocationRepo(pool)

	north := &domain.Warehouse{ID: uuid.New(), TenantID: tenant, Name: "Nord", Kind: domain.WarehouseKindExternal, ContactName: "Test Person", IsActive: true}
	must(t, warehouses.Create(ctx, north))
	zone := &domain.Zone{ID: uuid.New(), WarehouseID: north.ID, TenantID: tenant, Name: "Halle"}
	must(t, zones.Create(ctx, zone))
	rack := &domain.Rack{ID: uuid.New(), ZoneID: zone.ID, TenantID: tenant, Name: "R1", Levels: 1, BaysPerLevel: 1}
	must(t, racks.Create(ctx, rack))
	must(t, places.Create(ctx, &domain.StockLocation{ID: uuid.New(), TenantID: foreign, Code: "FREMD", Enabled: true}))

	// Places from before the migration only know their rack.
	old := uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO stock_locations(id,rack_id,tenant_id,code) VALUES($1,$2,$3,'A-01')`, old, rack.ID, tenant)
	must(t, err)
	migration, err := os.ReadFile("../../../migrations/003_external_warehouses.sql")
	must(t, err)
	_, err = pool.Exec(ctx, string(migration))
	must(t, err)

	place, err := places.GetByID(ctx, old, tenant)
	must(t, err)
	if place.WarehouseID == nil || *place.WarehouseID != north.ID || place.ZoneID == nil || !place.IsActive || !place.Enabled {
		t.Fatalf("%+v", place)
	}
	list, err := places.Directory(ctx, tenant)
	must(t, err)
	if len(list) != 1 || list[0].WarehouseName != "Nord" || list[0].ZoneName != "Halle" || list[0].RackName != "R1" || !list[0].IsActive {
		t.Fatalf("%+v", list)
	}
	if ids, err := warehouses.PlaceIDs(ctx, north.ID, foreign); err != nil || len(ids) != 0 {
		t.Fatal("places of another company", ids, err)
	}
	if ids, err := warehouses.PlaceIDs(ctx, north.ID, tenant); err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}

	// A closed warehouse closes its places without changing them.
	north.IsActive = false
	must(t, warehouses.Update(ctx, north))
	place, err = places.GetByID(ctx, old, tenant)
	must(t, err)
	if place.IsActive || !place.Enabled {
		t.Fatalf("%+v", place)
	}
	place.Code = "A-02"
	must(t, places.Update(ctx, place))
	north.IsActive = true
	must(t, warehouses.Update(ctx, north))
	if place, err = places.GetByID(ctx, old, tenant); err != nil || !place.IsActive || place.Code != "A-02" {
		t.Fatalf("%+v %v", place, err)
	}
	got, err := warehouses.GetByID(ctx, north.ID, tenant)
	must(t, err)
	if got.Kind != domain.WarehouseKindExternal || got.ContactName != "Test Person" {
		t.Fatalf("%+v", got)
	}

	foreignCopy := *north
	foreignCopy.TenantID = foreign
	if err := warehouses.Update(ctx, &foreignCopy); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("foreign warehouse changed", err)
	}
	foreignRack := *rack
	foreignRack.TenantID = foreign
	if err := racks.Update(ctx, &foreignRack); !errors.Is(err, domain.ErrRackNotFound) {
		t.Fatal("foreign rack changed", err)
	}
}
