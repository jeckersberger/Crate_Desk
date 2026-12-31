package postgres

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

func TestLogoRepositoryIsolatesTenants(t *testing.T) {
	smtp, a, b := smtpDB(t)
	ctx := context.Background()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "007_tenant_logos.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := smtp.pool.Exec(ctx, string(raw)); err != nil {
		t.Fatal(err)
	}
	repo := NewLogoRepo(smtp.pool)
	logo := func(value string) *domain.TenantLogo {
		return &domain.TenantLogo{Image: []byte(value), ContentType: "image/png", Width: 20, Height: 10, Version: value}
	}
	for _, save := range []struct {
		value string
	}{{"alt"}, {"neu"}} {
		if err := repo.Save(ctx, a, logo(save.value)); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := repo.Get(ctx, a); err != nil || got == nil || string(got.Image) != "neu" || got.Version != "neu" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, err := repo.Get(ctx, b); err != nil || got != nil {
		t.Fatalf("foreign logo %+v, %v", got, err)
	}
	if got, err := repo.GetSole(ctx); err != nil || got != nil {
		t.Fatalf("public logo with two companies %+v, %v", got, err)
	}
	if _, err := smtp.pool.Exec(ctx, `UPDATE tenants SET is_active=false WHERE id=$1`, b); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetSole(ctx); err != nil || got == nil {
		t.Fatalf("public logo missing: %v", err)
	}
	if err := repo.Delete(ctx, b); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.Get(ctx, a); got == nil {
		t.Fatal("deleting for another tenant removed the logo")
	}
	if err := repo.Delete(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.Get(ctx, a); got != nil {
		t.Fatal("logo still present")
	}
}
