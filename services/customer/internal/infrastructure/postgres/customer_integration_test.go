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
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

func customerPool(t *testing.T) *pgxpool.Pool {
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
	schema := "customer_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	return pool
}

func expectStatus(t *testing.T, err error, status int) {
	t.Helper()
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != status {
		t.Fatalf("expected status %d, got %v", status, err)
	}
}

func TestCustomersContactsAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	pool := customerPool(t)
	for run := 0; run < 2; run++ { // migrations must be repeatable on an existing database
		if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	customers := application.NewCustomerService(NewCustomerRepo(pool), zerolog.Nop())
	contacts := application.NewContactService(NewContactRepo(pool), NewNoteRepo(pool), zerolog.Nop())
	tenant, foreign := uuid.New(), uuid.New()

	created, err := customers.Create(ctx, tenant, application.CreateCustomerRequest{
		CompanyName: " Bühne 100% GmbH ", Mobile: "0170 1", Website: "buehne.example", BillingAddressCity: "Nürnberg", ShippingAddressCity: "Fürth", Email: "info@buehne.example",
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := customers.GetByID(ctx, created.ID, tenant)
	if err != nil || stored.CompanyName != "Bühne 100% GmbH" || stored.Mobile != "0170 1" || stored.ShippingAddressCity != "Fürth" || stored.Website != "https://buehne.example" {
		t.Fatalf("stored %+v, %v", stored, err)
	}
	if _, err := customers.Create(ctx, tenant, application.CreateCustomerRequest{CompanyName: "Andere Firma"}); err != nil {
		t.Fatal(err)
	}
	if _, err := customers.GetByID(ctx, created.ID, foreign); err == nil {
		t.Fatal("foreign tenant read the customer")
	}

	// Contact persons: only one is the main contact, foreign tenants cannot attach any.
	first, err := contacts.Create(ctx, tenant, application.CreateContactRequest{CustomerID: created.ID, FirstName: "Erika", LastName: "Muster", IsPrimary: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := contacts.Create(ctx, tenant, application.CreateContactRequest{CustomerID: created.ID, FirstName: "Max", LastName: "Neu", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	list, err := contacts.ListByCustomer(ctx, tenant, created.ID)
	if err != nil || len(list) != 2 || !list[0].IsPrimary || list[0].FirstName != "Max" || list[1].IsPrimary {
		t.Fatalf("contacts %+v, %v", list, err)
	}
	_, err = contacts.Create(ctx, foreign, application.CreateContactRequest{CustomerID: created.ID, FirstName: "A", LastName: "B"})
	expectStatus(t, err, 400)
	if _, err := contacts.AddNote(ctx, tenant, first.ID, nil, application.CreateContactNoteRequest{Content: "Rückruf am Montag"}); err != nil {
		t.Fatal(err)
	}
	_, err = contacts.AddNote(ctx, foreign, first.ID, nil, application.CreateContactNoteRequest{Content: "fremd"})
	expectStatus(t, err, 404)

	// Search covers name, place and contact person; wildcards are ordinary characters.
	for search, want := range map[string]int64{"nürnb": 1, "Erika Mus": 1, "100%": 1, "%": 1, "info@": 1, "fehlt": 0, "": 2} {
		items, total, err := customers.List(ctx, tenant, domain.CustomerFilter{Search: search})
		if err != nil || total != want || int64(len(items)) != want {
			t.Fatalf("search %q: total %d, items %d, %v", search, total, len(items), err)
		}
	}
	if _, total, err := customers.List(ctx, foreign, domain.CustomerFilter{}); err != nil || total != 0 {
		t.Fatalf("foreign list %d, %v", total, err)
	}

	// Archived customers disappear from lists, stay readable for old invoices and can be restored.
	expectStatus(t, customers.Delete(ctx, created.ID, foreign), 404)
	if err := customers.Delete(ctx, created.ID, tenant); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := customers.List(ctx, tenant, domain.CustomerFilter{}); total != 1 {
		t.Fatalf("archived customer still listed: %d", total)
	}
	if items, total, _ := customers.List(ctx, tenant, domain.CustomerFilter{Archived: true}); total != 1 || items[0].ID != created.ID {
		t.Fatalf("archive holds %d", total)
	}
	active := true
	if restored, err := customers.Update(ctx, created.ID, tenant, application.UpdateCustomerRequest{IsActive: &active}); err != nil || !restored.IsActive {
		t.Fatalf("restore: %+v, %v", restored, err)
	}
	if _, total, _ := customers.List(ctx, tenant, domain.CustomerFilter{}); total != 2 {
		t.Fatalf("restored customer missing: %d", total)
	}
}

// The former combined field held VAT IDs and tax numbers; only clear VAT IDs move over.
func TestMigrationSeparatesTaxNumbers(t *testing.T) {
	ctx := context.Background()
	pool := customerPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	tenant := uuid.New()
	cases := map[string][2]string{ // former value -> VAT ID, tax number
		"DE 123.456.789": {"DE123456789", ""}, "atu12345678": {"ATU12345678", ""}, "GR123456789": {"EL123456789", ""}, "CHE-123.456.789 MWST": {"CHE123456789MWST", ""},
		"123/456/78901": {"", "123/456/78901"}, "HRB 12345": {"", "HRB 12345"}, "DE12345": {"", "DE12345"}, "Steuernummer folgt": {"", "Steuernummer folgt"}, "": {"", ""},
	}
	for value := range cases {
		if _, err := pool.Exec(ctx, `INSERT INTO customers (id, tenant_id, company_name, customer_number, tax_id) VALUES ($1, $2, $3, $4, $5)`, uuid.New(), tenant, "Kunde "+value, uuid.NewString(), value); err != nil {
			t.Fatal(err)
		}
	}
	migration, err := os.ReadFile("../../../migrations/003_einvoice_fields.sql")
	if err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 2; run++ {
		if _, err := pool.Exec(ctx, string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	service := application.NewCustomerService(NewCustomerRepo(pool), zerolog.Nop())
	customers, _, err := service.List(ctx, tenant, domain.CustomerFilter{PerPage: 50})
	if err != nil || len(customers) != len(cases) {
		t.Fatalf("%d customers, %v", len(customers), err)
	}
	active := true
	for _, customer := range customers {
		want := cases[customer.TaxID]
		if customer.VatID != want[0] || customer.TaxNumber != want[1] {
			t.Errorf("%q became %q and %q", customer.TaxID, customer.VatID, customer.TaxNumber)
		}
		// Every migrated customer must stay editable.
		if _, err := service.Update(ctx, customer.ID, tenant, application.UpdateCustomerRequest{IsActive: &active}); err != nil {
			t.Errorf("%q: %v", customer.TaxID, err)
		}
	}
}

func TestInvoicingFields(t *testing.T) {
	ctx := context.Background()
	pool := customerPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	service := application.NewCustomerService(NewCustomerRepo(pool), zerolog.Nop())
	tenant := uuid.New()
	created, err := service.Create(ctx, tenant, application.CreateCustomerRequest{
		CompanyName: "Stadt Musterstadt", VatID: "de 123 456 789", TaxNumber: "123/456/78901", LeitwegID: "04011000-1234512345-06", ElectronicAddress: "rechnung@example.invalid",
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := service.GetByID(ctx, created.ID, tenant)
	if err != nil || stored.VatID != "DE123456789" || stored.TaxID != "DE123456789" || stored.TaxNumber != "123/456/78901" || stored.LeitwegID != "04011000-1234512345-06" ||
		stored.ElectronicAddress != "rechnung@example.invalid" || stored.ElectronicAddressScheme != "EM" {
		t.Fatalf("stored %+v, %v", stored, err)
	}

	// Older clients still send the combined field.
	number, empty := "111/222/33333", ""
	updated, err := service.Update(ctx, created.ID, tenant, application.UpdateCustomerRequest{TaxID: &number})
	if err != nil || updated.VatID != "" || updated.TaxNumber != number || updated.TaxID != number {
		t.Fatalf("legacy update %+v, %v", updated, err)
	}
	updated, err = service.Update(ctx, created.ID, tenant, application.UpdateCustomerRequest{ElectronicAddress: &empty, TaxNumber: &empty})
	if err != nil || updated.ElectronicAddressScheme != "" || updated.TaxID != "" {
		t.Fatalf("cleared %+v, %v", updated, err)
	}

	for name, request := range map[string]application.CreateCustomerRequest{
		"tax number as VAT ID": {VatID: "123/456/78901"}, "Leitweg-ID": {LeitwegID: "04011000-1234512345-07"}, "scheme missing": {ElectronicAddress: "4012345000009"},
		"scheme unknown": {ElectronicAddress: "4012345000009", ElectronicAddressScheme: "XX"}, "no e-mail": {ElectronicAddress: "keine Adresse", ElectronicAddressScheme: "em"},
	} {
		request.CompanyName = "A"
		if _, err := service.Create(ctx, tenant, request); err == nil {
			t.Error(name)
		} else {
			expectStatus(t, err, 400)
		}
	}
}

func TestTooLongAndUnsafeValuesAreRejected(t *testing.T) {
	ctx := context.Background()
	service := application.NewCustomerService(NewCustomerRepo(nil), zerolog.Nop()) // must fail before the database
	for name, request := range map[string]application.CreateCustomerRequest{
		"empty name": {CompanyName: "  "}, "long name": {CompanyName: strings.Repeat("ä", 256)}, "long zip": {CompanyName: "A", BillingAddressZip: strings.Repeat("1", 21)},
		"email": {CompanyName: "A", Email: "keine Adresse"}, "script link": {CompanyName: "A", Website: "javascript://x/%0aalert(1)"}, "null byte": {CompanyName: "A\x00"},
	} {
		_, err := service.Create(ctx, uuid.New(), request)
		if err == nil {
			t.Fatal(name)
		}
		expectStatus(t, err, 400)
	}
}
