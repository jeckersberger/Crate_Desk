package postgres

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

func TestReviewFieldsAndVendorHistory(t *testing.T) {
	pool := migrated(t)
	ctx, repo := context.Background(), NewExpenseRepo(pool)
	service := application.NewExpenseService(repo, NewCategoryRepo(pool), zerolog.Nop())
	tenant, other, user := uuid.New(), uuid.New(), uuid.New()

	unsure, err := service.Create(ctx, tenant, user, application.ExpenseInput{Description: ptr("Foto"), Amount: ptr(int64(500)), ExpenseDate: ptr("2026-12-01"), Vendor: ptr("Falsch gelesen"),
		VendorIBAN: ptr("DE89370400440532013000"), ReviewFields: ptr([]string{"vendor", "amount", "amount"})})
	must(t, err)
	plain, err := service.Create(ctx, tenant, user, application.ExpenseInput{Description: ptr("Von Hand"), Amount: ptr(int64(700)), ExpenseDate: ptr("2026-11-01"), Vendor: ptr("Kabelhandel Nord GmbH"),
		VendorIBAN: ptr("DE89370400440532013000"), BookingAccount: ptr("4980")})
	must(t, err)
	loaded, err := service.GetByID(ctx, unsure.ID, tenant)
	must(t, err)
	if !slices.Equal(loaded.ReviewFields, []string{"vendor", "amount"}) || plain.ReviewFields == nil || len(plain.ReviewFields) != 0 {
		t.Fatalf("Prüfliste: %v, %v", loaded.ReviewFields, plain.ReviewFields)
	}
	items, total, err := service.List(ctx, tenant, domain.ExpenseFilter{Review: true})
	must(t, err)
	if total != 1 || items[0].ID != unsure.ID {
		t.Fatalf("Filter: %d", total)
	}

	// Ein selbst noch ungeprüfter Name darf nicht als bekannt gelten.
	known, err := repo.LastFromVendor(ctx, tenant, "DE89370400440532013000", "", "")
	must(t, err)
	if known == nil || known.Vendor != "Kabelhandel Nord GmbH" || known.BookingAccount != "4980" {
		t.Fatalf("Lieferant: %+v", known)
	}
	byName, err := repo.LastFromVendor(ctx, tenant, "", "", "kabelhandel nord gmbh")
	must(t, err)
	foreign, err := repo.LastFromVendor(ctx, other, "DE89370400440532013000", "", "Kabelhandel Nord GmbH")
	must(t, err)
	empty, err := repo.LastFromVendor(ctx, tenant, "", "", "")
	must(t, err)
	if byName == nil || foreign != nil || empty != nil {
		t.Fatalf("Name %v, fremde Firma %v, leer %v", byName, foreign, empty)
	}

	_, err = service.Approve(ctx, unsure.ID, tenant, user)
	mustFail(t, "Freigabe ungeprüfter Angaben", err)
	_, err = service.Update(ctx, unsure.ID, tenant, application.ExpenseInput{ReviewFields: ptr([]string{})})
	must(t, err)
	_, err = service.Approve(ctx, unsure.ID, tenant, user)
	must(t, err)
	_, err = pool.Exec(ctx, `UPDATE expenses SET review_fields = '{amount}' WHERE id = $1`, unsure.ID)
	mustFail(t, "Prüfliste nach der Freigabe ändern", err)
}
