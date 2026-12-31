package postgres

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

func TestUpdateRequestReachesOnlyOutdatedDevicesOfTheTenant(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for the device update test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "scanner_update_" + uuid.New().String()[:8]
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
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
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
	})
	if err = database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}

	repo, tenant, other := NewDeviceRepo(pool), uuid.New(), uuid.New()
	register := func(owner uuid.UUID, name, version string, code int) uuid.UUID {
		t.Helper()
		now := time.Now()
		device := &domain.ScannerDevice{ID: uuid.New(), TenantID: owner, DeviceID: name, DeviceName: name, LastSeen: &now, AppVersion: version, AppVersionCode: code}
		if err := repo.Upsert(ctx, device); err != nil {
			t.Fatal(err)
		}
		return device.ID
	}
	pending := func(owner uuid.UUID, name string) bool {
		t.Helper()
		device, err := repo.GetByDeviceID(ctx, owner, name)
		if err != nil {
			t.Fatal(err)
		}
		return device.UpdatePending && device.UpdateRequestedAt != nil
	}
	old := register(tenant, "old", "2.4.0", 20400)
	register(tenant, "second", "2.4.0", 20400)
	register(tenant, "current", "2.5.0", 20500)
	register(tenant, "silent", "", 0) // reports no version, does not know the command
	foreign := register(other, "foreign", "2.4.0", 20400)

	if count, err := repo.RequestUpdate(ctx, tenant, &foreign, 20500); err != nil || count != 0 {
		t.Fatalf("foreign device reached: %d, %v", count, err)
	}
	if count, err := repo.RequestUpdate(ctx, tenant, &old, 20500); err != nil || count != 1 || !pending(tenant, "old") || pending(tenant, "second") {
		t.Fatalf("single device: %d, %v", count, err)
	}
	if count, err := repo.RequestUpdate(ctx, tenant, nil, 20500); err != nil || count != 2 {
		t.Fatalf("all devices: %d, %v", count, err)
	}
	if pending(tenant, "current") || pending(tenant, "silent") || pending(other, "foreign") {
		t.Fatal("a device without need was asked to update")
	}
	// The next registration after the installation closes the request.
	register(tenant, "old", "2.5.0", 20500)
	if pending(tenant, "old") || !pending(tenant, "second") {
		t.Fatal("registration of the new version did not close exactly its own request")
	}
}
