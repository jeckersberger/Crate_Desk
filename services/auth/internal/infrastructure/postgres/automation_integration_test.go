package postgres

import (
	"context"
	"slices"
	"testing"
)

func TestAutomationFindsOnlyActivePeopleOfTheCompany(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewAutomationRepo(pool)
	tenant, other := addTenant(t, pool), addTenant(t, pool)
	admin, manager, gone := addUser(t, pool, tenant, "admin"), addUser(t, pool, tenant, "manager"), addUser(t, pool, tenant, "admin")
	addUser(t, pool, tenant, "viewer")
	addUser(t, pool, other, "admin")
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Recipients(ctx, tenant, []string{"admin", "manager"})
	if err != nil || len(got) != 2 || !slices.Contains(got, admin) || !slices.Contains(got, manager) {
		t.Fatalf("%v %v", got, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE tenants SET is_active = false WHERE id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if got, err = repo.Recipients(ctx, tenant, []string{"admin"}); err != nil || len(got) != 0 {
		t.Fatalf("stillgelegte Firma: %v %v", got, err)
	}
	if got, err = repo.ActiveTenants(ctx); err != nil || slices.Contains(got, tenant) || !slices.Contains(got, other) {
		t.Fatalf("%v %v", got, err)
	}
}
