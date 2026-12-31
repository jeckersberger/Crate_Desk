package postgres

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

func daysFromToday(t *testing.T, days int) string {
	t.Helper()
	today, err := time.Parse("2006-01-02", domain.Today())
	must(t, err)
	return today.AddDate(0, 0, days).Format("2006-01-02")
}

func count(t *testing.T, pool *pgxpool.Pool, where string, args ...any) (n int) {
	t.Helper()
	must(t, pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM expenses WHERE `+where, args...).Scan(&n))
	return n
}

func recurringService(pool *pgxpool.Pool) *application.RecurringService {
	return application.NewRecurringService(NewRecurringRepo(pool), NewCategoryRepo(pool), zerolog.Nop())
}

func TestDueExpensesAreCreatedOnce(t *testing.T) {
	pool := migrated(t)
	ctx, tenant, other := context.Background(), uuid.New(), uuid.New()
	service := recurringService(pool)
	categories, err := application.NewCategoryService(NewCategoryRepo(pool), zerolog.Nop()).CreateDefaults(ctx, tenant)
	must(t, err)

	input := application.RecurringInput{Name: ptr("Lagermiete"), Amount: ptr(int64(119000)), VATRate: ptr(1900), Vendor: ptr("Vermieter"), Frequency: ptr("weekly"),
		NextDate: ptr(daysFromToday(t, 1)), CategoryID: ptr(categories[0].ID.String())}
	_, err = service.Create(ctx, other, input)
	mustFail(t, "Kategorie einer anderen Firma", err)
	plan, err := service.Create(ctx, tenant, input)
	must(t, err)
	if service.RunDue(ctx) != 0 || count(t, pool, "TRUE") != 0 {
		t.Fatal("vor dem Termin angelegt")
	}

	// Der Server stand still: Drei Termine sind fällig, mehrere Läufe starten gleichzeitig.
	_, err = pool.Exec(ctx, `UPDATE recurring_expenses SET next_date=$2 WHERE id=$1`, plan.ID, daysFromToday(t, -14))
	must(t, err)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() { recurringService(pool).RunDue(ctx) })
	}
	wait.Wait()
	if n := count(t, pool, "tenant_id=$1 AND recurring_id=$2 AND status='pending' AND amount=119000 AND vat_amount=19000 AND category_id=$3", tenant, plan.ID, categories[0].ID); n != 3 {
		t.Fatalf("%d statt 3 Ausgaben", n)
	}
	plan, err = NewRecurringRepo(pool).GetByID(ctx, plan.ID, tenant)
	must(t, err)
	if plan.NextDate != daysFromToday(t, 7) || service.RunDue(ctx) != 0 {
		t.Fatalf("nächster Termin %s", plan.NextDate)
	}

	// Zurückgestellter Termin: vorhandene Ausgaben entstehen kein zweites Mal.
	_, err = service.Update(ctx, plan.ID, tenant, application.RecurringInput{NextDate: ptr(daysFromToday(t, -14)), Amount: ptr(int64(5))})
	must(t, err)
	if n := count(t, pool, "TRUE"); n != 3 {
		t.Fatalf("doppelt angelegt: %d", n)
	}

	// Ein gelöschter Entwurf kommt nicht wieder, freigegebene überleben das Löschen der Vorlage.
	expenses := NewExpenseRepo(pool)
	list, _, err := expenses.List(ctx, tenant, domain.ExpenseFilter{Page: 1, PerPage: 10})
	must(t, err)
	if len(list) != 3 || list[0].RecurringID == nil || *list[0].RecurringID != plan.ID {
		t.Fatalf("Verweis fehlt: %+v", list)
	}
	must(t, expenses.Delete(ctx, list[0].ID, tenant))
	_, err = pool.Exec(ctx, `UPDATE expenses SET status='approved' WHERE id=$1`, list[1].ID)
	must(t, err)
	if service.RunDue(ctx) != 0 {
		t.Fatal("gelöschter Entwurf wurde neu angelegt")
	}
	mustFail(t, "Löschen durch andere Firma", service.Delete(ctx, plan.ID, other))
	_, err = service.Update(ctx, plan.ID, other, application.RecurringInput{Amount: ptr(int64(1))})
	mustFail(t, "Ändern durch andere Firma", err)
	must(t, service.Delete(ctx, plan.ID, tenant))
	if n := count(t, pool, "recurring_id=$1", plan.ID); n != 2 {
		t.Fatalf("nach dem Löschen der Vorlage: %d", n)
	}
}

func TestPausedPlanSkipsMissedTerms(t *testing.T) {
	pool := migrated(t)
	ctx, tenant, service := context.Background(), uuid.New(), recurringService(pool)
	plan, err := service.Create(ctx, tenant, application.RecurringInput{Name: ptr("Lizenz"), Amount: ptr(int64(990)), Frequency: ptr("weekly"), NextDate: ptr(domain.Today())})
	must(t, err)
	if count(t, pool, "TRUE") != 1 || plan.NextDate != daysFromToday(t, 7) {
		t.Fatalf("heutiger Termin fehlt: %+v", plan)
	}
	_, err = service.Update(ctx, plan.ID, tenant, application.RecurringInput{IsActive: ptr(false)})
	must(t, err)
	_, err = pool.Exec(ctx, `UPDATE recurring_expenses SET next_date=$2 WHERE id=$1`, plan.ID, daysFromToday(t, -20))
	must(t, err)
	if service.RunDue(ctx) != 0 {
		t.Fatal("trotz Pause angelegt")
	}
	plan, err = service.Update(ctx, plan.ID, tenant, application.RecurringInput{IsActive: ptr(true)})
	must(t, err)
	if !plan.IsActive || plan.NextDate != daysFromToday(t, 1) || count(t, pool, "TRUE") != 1 {
		t.Fatalf("nach der Pause: %+v", plan)
	}
}

func TestCategoryBudgetIgnoresCancelledExpenses(t *testing.T) {
	pool := migrated(t)
	ctx, tenant := context.Background(), uuid.New()
	categories, err := application.NewCategoryService(NewCategoryRepo(pool), zerolog.Nop()).CreateDefaults(ctx, tenant)
	must(t, err)
	budgets := application.NewBudgetService(NewBudgetRepo(pool), NewCategoryRepo(pool), zerolog.Nop())
	request := application.CreateBudgetRequest{Name: "Miete", ScopeType: "category", ScopeID: categories[0].ID.String(), PeriodType: "yearly", Amount: 100000}
	_, err = budgets.Create(ctx, uuid.New(), request)
	mustFail(t, "Kategorie einer anderen Firma", err)
	_, err = budgets.Create(ctx, tenant, request)
	must(t, err)
	for _, status := range []string{"pending", "approved", "rejected", "cancelled"} {
		_, err = pool.Exec(ctx, `INSERT INTO expenses(tenant_id,description,amount,category_id,expense_date,status) VALUES($1,'x',1000,$2,$3,$4)`, tenant, categories[0].ID, domain.Today(), status)
		must(t, err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO expenses(tenant_id,description,amount,category_id,expense_date) VALUES($1,'andere Kategorie',1000,$2,$3)`, tenant, categories[1].ID, domain.Today())
	must(t, err)
	list, _, err := budgets.List(ctx, tenant, domain.BudgetFilter{})
	must(t, err)
	if len(list) != 1 || list[0].SpentAmount != 2000 {
		t.Fatalf("verbraucht: %+v", list[0])
	}
}

func insertOldPlans(t *testing.T, pool *pgxpool.Pool, tenant uuid.UUID) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `INSERT INTO recurring_expenses(tenant_id,name,amount,frequency,next_date) VALUES
		($1,'überfällig',100,'monthly','2020-01-31'), ($1,'ohne Termin',100,'monthly',NULL), ($1,'unbekannt',100,'daily','2099-01-31'), ($1,'gut',100,'monthly','2099-01-31')`, tenant)
	must(t, err)
}

// Nach dem Update darf nicht auf einen Schlag eine Ausgabe je verpasstem Monat entstehen.
func checkOldPlans(t *testing.T, pool *pgxpool.Pool, tenant uuid.UUID) {
	t.Helper()
	list, _, err := NewRecurringRepo(pool).List(context.Background(), tenant, domain.RecurringExpenseFilter{})
	must(t, err)
	if len(list) != 4 || !list[0].IsActive || list[0].Name != "gut" || list[0].AnchorDay != 31 || list[1].IsActive || list[2].IsActive || list[3].IsActive {
		t.Fatalf("alte Vorlagen: %+v", list)
	}
}
