package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func TestPublicCompanyNamesOnlyTheSingleActiveCompany(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewTenantRepo(pool)
	// Only this test may see its companies, whatever else the database contains.
	if _, err := pool.Exec(ctx, `UPDATE tenants SET is_active = false`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.PublicCompany(ctx); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("ohne Firma: %v", err)
	}
	tenant := addTenant(t, pool)
	company, err := repo.PublicCompany(ctx)
	if err != nil || company.Name != "Firma" || company.Slug != tenant.String() || company.Hosting != "" {
		t.Fatalf("ohne Angaben: %+v %v", company, err)
	}
	configs := NewConfigRepo(pool)
	for key, value := range map[string]string{
		"company.details": `{"managing_director":"Kim Muster","vat_id":"DE123456789","tax_number":"12/345/67890"}`,
		"company.legal":   `{"hosting":"Eigener Server","imprint_extra":"Zusatz"}`,
	} {
		if err = configs.Set(ctx, tenant, key, json.RawMessage(value)); err != nil {
			t.Fatal(err)
		}
	}
	company, err = repo.PublicCompany(ctx)
	if err != nil || company.ManagingDirector != "Kim Muster" || company.VatID != "DE123456789" || company.Hosting != "Eigener Server" || company.ImprintExtra != "Zusatz" {
		t.Fatalf("mit Angaben: %+v %v", company, err)
	}
	for value, want := range map[string]bool{`{"enabled":true}`: true, `{"enabled":false}`: false, `{"enabled":"true"}`: false, `{}`: false} {
		if err = configs.Set(ctx, tenant, "finance.kleinunternehmer", json.RawMessage(value)); err != nil {
			t.Fatal(err)
		}
		if shop, err := repo.ShopCompany(ctx); err != nil || shop.TenantID != tenant || shop.Name != "Firma" || shop.Kleinunternehmer != want {
			t.Fatalf("%s: %+v %v", value, shop, err)
		}
	}
	addTenant(t, pool)
	if _, err = repo.PublicCompany(ctx); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("mehrere Firmen dürfen nicht genannt werden: %v", err)
	}
}
