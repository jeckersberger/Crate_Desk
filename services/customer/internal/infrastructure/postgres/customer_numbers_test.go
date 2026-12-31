package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
)

func TestCustomerNumbers(t *testing.T) {
	ctx, pool := context.Background(), customerPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	svc := application.NewCustomerService(NewCustomerRepo(pool), zerolog.Nop())
	tenant, other := uuid.New(), uuid.New()
	create := func(tenant uuid.UUID, name, number string) (string, uuid.UUID, error) {
		c, err := svc.Create(ctx, tenant, application.CreateCustomerRequest{CompanyName: name, CustomerNumber: number})
		if err != nil {
			return "", uuid.Nil, err
		}
		return c.CustomerNumber, c.ID, nil
	}
	must := func(want string, tenant uuid.UUID, name, number string) uuid.UUID {
		t.Helper()
		got, id, err := create(tenant, name, number)
		if err != nil || got != want {
			t.Fatalf("%s: %q, %v; want %q", name, got, err, want)
		}
		return id
	}
	must("K-1001", tenant, "Eins", "")
	must("k-1002", tenant, "Eigene", " k-1002 ")
	id := must("K-1003", tenant, "Nächste freie", "")
	must("K-1001", other, "Andere Firma", "")
	if _, _, err := create(tenant, "Doppelt", "K-1001"); !errors.Is(err, errNumberTaken) {
		t.Fatalf("duplicate number: %v", err)
	}

	set := func(number string) error {
		phone := "0911"
		_, err := svc.Update(ctx, id, tenant, application.UpdateCustomerRequest{CustomerNumber: &number, Phone: &phone})
		return err
	}
	if err := set("K-1001"); !errors.Is(err, errNumberTaken) {
		t.Fatalf("update to a taken number: %v", err)
	}
	if err := set("K-1003"); err != nil {
		t.Fatalf("unchanged number: %v", err)
	}
	// Alte Datenbestände können Doppelte enthalten; das Bearbeiten bleibt möglich.
	if _, err := pool.Exec(ctx, `UPDATE customers SET customer_number='K-1001' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := set("K-1001"); err != nil {
		t.Fatalf("editing an old duplicate: %v", err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[string]bool{}
	for range 20 {
		wg.Go(func() {
			number, _, err := create(tenant, "Gleichzeitig", "")
			mu.Lock()
			defer mu.Unlock()
			if err != nil || seen[number] {
				t.Errorf("number %q twice or failed: %v", number, err)
			}
			seen[number] = true
		})
	}
	wg.Wait()
}

func TestMigrationNumbersExistingCustomers(t *testing.T) {
	ctx, pool := context.Background(), customerPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	tenant := uuid.New()
	for _, step := range []string{
		`DROP TABLE customer_number_counters`,
		`INSERT INTO customers (id, tenant_id, company_name, customer_number, created_at) VALUES
			(gen_random_uuid(), '` + tenant.String() + `', 'Zweiter', NULL, '2026-02-01'),
			(gen_random_uuid(), '` + tenant.String() + `', 'Erster', ' ', '2026-01-01'),
			(gen_random_uuid(), '` + tenant.String() + `', 'Eigene', 'K-1500', '2026-03-01'),
			(gen_random_uuid(), '` + tenant.String() + `', 'Alt', '4711', '2026-04-01')`,
	} {
		if _, err := pool.Exec(ctx, step); err != nil {
			t.Fatal(err)
		}
	}
	migration, err := os.ReadFile("../../../migrations/006_customer_numbers.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"Erster": "K-1501", "Zweiter": "K-1502", "Eigene": "K-1500", "Alt": "4711"} {
		var got string
		if err := pool.QueryRow(ctx, `SELECT customer_number FROM customers WHERE tenant_id=$1 AND company_name=$2`, tenant, name).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", name, got, err, want)
		}
	}
	created, err := application.NewCustomerService(NewCustomerRepo(pool), zerolog.Nop()).Create(ctx, tenant, application.CreateCustomerRequest{CompanyName: "Neu"})
	if err != nil || created.CustomerNumber != "K-1503" {
		t.Fatalf("next number: %+v, %v", created, err)
	}
}
