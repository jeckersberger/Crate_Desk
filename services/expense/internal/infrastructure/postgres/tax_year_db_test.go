package postgres

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

func TestTaxYearCountsByPaymentDate(t *testing.T) {
	pool := migrated(t)
	ctx, tenant, user := context.Background(), uuid.New(), uuid.New()
	repo := NewExpenseRepo(pool)
	service := application.NewExpenseService(repo, NewCategoryRepo(pool), zerolog.Nop())
	create := func(name, date, paid string, approve bool) *domain.Expense {
		t.Helper()
		expense, err := service.Create(ctx, tenant, user, application.ExpenseInput{Description: ptr(name), Amount: ptr(int64(1000)), ExpenseDate: ptr(date), PaidDate: ptr(paid)})
		must(t, err)
		if approve {
			expense, err = service.Approve(ctx, expense.ID, tenant, user)
			must(t, err)
		}
		return expense
	}
	names := func(list []*domain.Expense) string {
		text := ""
		for _, expense := range list {
			text += expense.Description + " "
		}
		return text
	}
	check := func(year int, paid, open string) {
		t.Helper()
		result, err := service.TaxYear(ctx, tenant, year)
		must(t, err)
		if names(result.Paid) != paid || names(result.Open) != open {
			t.Fatalf("%d: bezahlt %q, offen %q", year, names(result.Paid), names(result.Open))
		}
	}
	create("Jahreswechsel", "2024-12-20", "2025-01-05", true)
	create("Vorauszahlung", "2025-01-10", "2024-12-31", true)
	unpaid := create("Unbezahlt", "2024-11-01", "", true)
	create("Ungeprüft", "2024-06-01", "2024-06-02", false)
	rejected := create("Abgelehnt", "2024-06-01", "2024-06-02", false)
	_, err := service.Reject(ctx, rejected.ID, tenant, "Privat")
	must(t, err)
	wrong := create("Storniert", "2024-06-01", "2024-06-02", true)
	_, err = service.Cancel(ctx, wrong.ID, tenant, user, "Doppelt")
	must(t, err)

	check(2024, "Vorauszahlung ", "Ungeprüft Unbezahlt ")
	check(2025, "Jahreswechsel ", "Unbezahlt ")
	check(2023, "", "")

	_, err = service.MarkPaid(ctx, unpaid.ID, uuid.New(), "2025-02-01")
	mustFail(t, "Zahltag durch andere Firma", err)
	_, err = service.MarkPaid(ctx, unpaid.ID, tenant, "2999-01-01")
	mustFail(t, "Zahltag in der Zukunft", err)
	_, err = pool.Exec(ctx, `UPDATE expenses SET paid_date='2025-02-01', amount=1 WHERE id=$1`, unpaid.ID)
	mustFail(t, "Betrag zusammen mit dem Zahltag ändern", err)

	// Bei gleichzeitigen Eingaben gewinnt genau eine.
	var group sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		group.Add(1)
		go func() {
			defer group.Done()
			_, errs[i] = service.MarkPaid(ctx, unpaid.ID, tenant, "2025-02-01")
		}()
	}
	group.Wait()
	booked := 0
	for _, err := range errs {
		if err == nil {
			booked++
		}
	}
	if booked != 1 {
		t.Fatalf("%d-mal gebucht: %v", booked, errs)
	}
	for _, sql := range []string{`UPDATE expenses SET paid_date='2025-03-01' WHERE id=$1`, `UPDATE expenses SET paid_date=NULL WHERE id=$1`} {
		_, err = pool.Exec(ctx, sql, unpaid.ID)
		mustFail(t, sql, err)
	}
	check(2024, "Vorauszahlung ", "Ungeprüft ")
	check(2025, "Jahreswechsel Unbezahlt ", "")
	cancelled, err := service.Cancel(ctx, unpaid.ID, tenant, user, "Falscher Zahltag")
	must(t, err)
	if cancelled.PaidDate != "2025-02-01" {
		t.Fatal("Zahltag ging beim Storno verloren")
	}
	check(2025, "Jahreswechsel ", "")

	// Eine veraltete Kopie überschreibt keine neuere Änderung.
	draft := create("Entwurf", "2025-05-01", "", false)
	old, err := repo.GetByID(ctx, draft.ID, tenant)
	must(t, err)
	_, err = service.Update(ctx, draft.ID, tenant, application.ExpenseInput{Notes: ptr("neu")})
	must(t, err)
	mustFail(t, "veraltete Kopie", repo.Update(ctx, old, domain.StatusPending))
}
