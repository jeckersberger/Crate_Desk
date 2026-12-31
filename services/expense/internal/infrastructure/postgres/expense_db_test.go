package postgres

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// testPool legt ein eigenes Schema in der Wegwerf-Datenbank an.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, schema := context.Background(), "expense_"+uuid.NewString()[:8]
	admin, err := pgxpool.New(ctx, dsn)
	must(t, err)
	_, err = admin.Exec(ctx, `CREATE SCHEMA `+schema)
	must(t, err)
	config, err := pgxpool.ParseConfig(dsn)
	must(t, err)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	must(t, err)
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	return pool
}

func migrated(t *testing.T) *pgxpool.Pool {
	pool := testPool(t)
	must(t, database.RunMigrations(context.Background(), pool, filepath.Join("..", "..", "..", "migrations")))
	return pool
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func mustFail(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: Fehler erwartet", what)
	}
}

func ptr[T any](value T) *T { return &value }

func TestExpenseLifecycleInDatabase(t *testing.T) {
	pool := migrated(t)
	ctx, log := context.Background(), zerolog.Nop()
	expenses, receipts := NewExpenseRepo(pool), NewReceiptRepo(pool)
	categories := application.NewCategoryService(NewCategoryRepo(pool), log)
	service := application.NewExpenseService(expenses, NewCategoryRepo(pool), log)
	files := application.NewReceiptService(receipts, expenses, log)
	tenant, other, user, project := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	list, err := categories.CreateDefaults(ctx, tenant)
	must(t, err)
	again, err := categories.CreateDefaults(ctx, tenant)
	must(t, err)
	if len(list) != 9 || len(again) != 9 {
		t.Fatalf("Standardkategorien: %d, %d", len(list), len(again))
	}

	input := application.ExpenseInput{
		Description: ptr("Mikrofonkabel"), Amount: ptr(int64(5_000_000_000)), VATRate: ptr(1900), Vendor: ptr("Musterhandel 100%"),
		ExpenseDate: ptr("2026-03-31"), DueDate: ptr("2026-04-14"), CategoryID: ptr(list[0].ID.String()), ProjectID: ptr(project.String()),
		VendorIBAN: ptr("DE00 1234 5678 9012 3456 78"),
	}
	expense, err := service.Create(ctx, tenant, user, input)
	must(t, err)
	_, err = service.Create(ctx, other, user, input)
	mustFail(t, "Kategorie einer anderen Firma", err)

	loaded, err := service.GetByID(ctx, expense.ID, tenant)
	must(t, err)
	if loaded.Amount != 5_000_000_000 || loaded.ExpenseDate != "2026-03-31" || loaded.DueDate != "2026-04-14" || *loaded.ProjectID != project || loaded.VendorIBAN != "DE00123456789012345678" || loaded.VATAmount != 798_319_328 {
		t.Fatalf("gelesen: %+v", loaded)
	}
	_, err = service.Update(ctx, expense.ID, tenant, application.ExpenseInput{Amount: ptr(int64(11900)), CategoryID: ptr("")})
	must(t, err)
	_, err = service.Update(ctx, expense.ID, other, application.ExpenseInput{Amount: ptr(int64(1))})
	mustFail(t, "Ändern durch andere Firma", err)
	_, err = service.Create(ctx, tenant, user, application.ExpenseInput{Description: ptr("Taxi"), Amount: ptr(int64(1070)), VATRate: ptr(700), ExpenseDate: ptr("2026-04-01")})
	must(t, err)

	content := append([]byte("%PDF-1.7\n"), 0, 1, 2, 255)
	receipt, err := files.AddReceipt(ctx, expense.ID, tenant, user, "beleg.pdf", content)
	must(t, err)
	download, err := files.Download(ctx, receipt.ID, expense.ID, tenant)
	must(t, err)
	if !bytes.Equal(download.Content, content) {
		t.Fatal("Dateiinhalt verändert")
	}
	_, err = files.Download(ctx, receipt.ID, expense.ID, other)
	mustFail(t, "Download durch andere Firma", err)
	_, err = files.AddReceipt(ctx, expense.ID, other, user, "x.pdf", content)
	mustFail(t, "Hochladen durch andere Firma", err)
	mustFail(t, "Löschen durch andere Firma", files.Delete(ctx, receipt.ID, expense.ID, other))

	items, total, err := service.List(ctx, tenant, domain.ExpenseFilter{Query: "100%", From: "2026-03-01", To: "2026-03-31", ProjectID: &project})
	must(t, err)
	if total != 1 || items[0].ReceiptCount != 1 || items[0].NetAmount != 10000 {
		t.Fatalf("Liste: %d %+v", total, items)
	}
	_, total, err = service.List(ctx, other, domain.ExpenseFilter{})
	must(t, err)
	if total != 0 {
		t.Fatal("fremde Belege sichtbar")
	}
	summary, err := service.Summary(ctx, tenant, domain.ExpenseFilter{From: "2026-01-01", To: "2026-12-31"})
	must(t, err)
	if summary.Gross != 12970 || summary.VAT != 1970 || summary.Count != 2 || len(summary.Months) != 2 || summary.Months[0].Month != "2026-03" || len(summary.Categories) != 1 {
		t.Fatalf("Auswertung: %+v", summary)
	}

	_, err = service.Approve(ctx, expense.ID, tenant, user)
	must(t, err)
	mustFail(t, "freigegebenen Beleg löschen", service.Delete(ctx, expense.ID, tenant))
	mustFail(t, "freigegebenen Beleg löschen (Datenbank)", expenses.Delete(ctx, expense.ID, tenant))
	mustFail(t, "Datei eines freigegebenen Belegs löschen", files.Delete(ctx, receipt.ID, expense.ID, tenant))
	mustFail(t, "veralteter Status", expenses.Update(ctx, loaded, domain.StatusPending))
	_, err = service.Reopen(ctx, expense.ID, tenant)
	mustFail(t, "Freigabe zurücknehmen", err)
	immutable := func(state string) {
		t.Helper()
		for _, sql := range []string{
			`UPDATE expenses SET amount=1 WHERE id=$1`, `UPDATE expenses SET status='pending' WHERE id=$1`,
			`UPDATE expenses SET status='cancelled' WHERE id=$1 AND cancellation_reason IS NULL OR id=$1 AND status='cancelled'`, `DELETE FROM expenses WHERE id=$1`,
			`UPDATE expense_receipts SET content='x' WHERE expense_id=$1`, `DELETE FROM expense_receipts WHERE expense_id=$1`,
		} {
			_, err := pool.Exec(ctx, sql, expense.ID)
			mustFail(t, state+": "+sql, err)
		}
	}
	immutable("freigegeben")
	_, err = service.Cancel(ctx, expense.ID, other, user, "x")
	mustFail(t, "Storno durch andere Firma", err)
	cancelled, err := service.Cancel(ctx, expense.ID, tenant, user, "Falscher Betrag")
	must(t, err)
	if cancelled.Status != domain.StatusCancelled || cancelled.Amount != 11900 || cancelled.ApprovedAt == nil || cancelled.CancelledAt == nil {
		t.Fatalf("Storno: %+v", cancelled)
	}
	immutable("storniert")
	mustFail(t, "stornierten Beleg löschen", service.Delete(ctx, expense.ID, tenant))
	mustFail(t, "Datei eines stornierten Belegs löschen", files.Delete(ctx, receipt.ID, expense.ID, tenant))
	summary, err = service.Summary(ctx, tenant, domain.ExpenseFilter{From: "2026-01-01", To: "2026-12-31"})
	must(t, err)
	if summary.Gross != 1070 || summary.Count != 1 {
		t.Fatalf("stornierter Beleg wird mitgezählt: %+v", summary)
	}

	open, err := service.Create(ctx, tenant, user, application.ExpenseInput{Description: ptr("Entwurf"), Amount: ptr(int64(100))})
	must(t, err)
	_, err = files.AddReceipt(ctx, open.ID, tenant, user, "entwurf.pdf", content)
	must(t, err)
	must(t, service.Delete(ctx, open.ID, tenant))
	var left int
	must(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM expense_receipts`).Scan(&left))
	if left != 1 {
		t.Fatal("Datei des gelöschten Entwurfs blieb liegen oder der festgeschriebene Beleg fehlt")
	}
}

func TestMigrationKeepsExistingExpenses(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	for _, name := range []string{"001_initial.sql", "002_recurring_budgets.sql"} {
		query, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", name))
		must(t, err)
		_, err = pool.Exec(ctx, string(query))
		must(t, err)
	}
	tenant, id := uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO expenses(id,tenant_id,description,amount) VALUES($1,$2,'Alt',4200)`, id, tenant)
	must(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO expense_receipts(expense_id,tenant_id,file_name,file_path) VALUES($1,$2,'alt.pdf','/alt.pdf')`, id, tenant)
	must(t, err)
	insertOldPlans(t, pool, tenant)
	for _, name := range []string{"003_expense_details_receipt_files.sql", "004_incoming_invoices.sql", "005_immutable_expenses.sql", "006_expense_paid_date.sql", "007_recurring_runs.sql", "008_review_fields.sql"} {
		query, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", name))
		must(t, err)
		_, err = pool.Exec(ctx, string(query))
		must(t, err)
	}
	expense, err := NewExpenseRepo(pool).GetByID(ctx, id, tenant)
	must(t, err)
	receipts, err := NewReceiptRepo(pool).ListByExpense(ctx, id, tenant)
	must(t, err)
	if expense.Amount != 4200 || expense.NetAmount != 4200 || expense.ReceiptCount != 0 || len(receipts) != 1 || receipts[0].Available {
		t.Fatalf("Altbestand: %+v %+v", expense, receipts)
	}
	checkOldPlans(t, pool, tenant)
}
