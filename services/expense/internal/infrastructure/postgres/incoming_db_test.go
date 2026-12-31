package postgres

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

func sampleInvoice(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "pkg", "common", "einvoice", "testdata", name))
	must(t, err)
	return raw
}

func TestIncomingInvoiceBecomesExpensesOnce(t *testing.T) {
	ctx, pool, tenant, user := context.Background(), migrated(t), uuid.New(), uuid.New()
	expenseRepo, categories := NewExpenseRepo(pool), NewCategoryRepo(pool)
	expenses := application.NewExpenseService(expenseRepo, categories, zerolog.Nop())
	service := application.NewIncomingService(NewIncomingRepo(pool), expenses, zerolog.Nop())
	receipts := application.NewReceiptService(NewReceiptRepo(pool), expenseRepo, zerolog.Nop())
	raw := sampleInvoice(t, "ubl-rechnung.xml")

	invoice, err := service.Upload(ctx, tenant, user, `C:\Post\Rechnung.xml`, raw)
	must(t, err)
	if invoice.Number != "L-2026-17" || invoice.Gross != 14635 || invoice.Blocked != "" || len(invoice.Warnings) != 0 || invoice.FileName != "Rechnung.xml" || invoice.DueDate != "2026-03-05" {
		t.Fatalf("falsch gelesen: %+v", invoice)
	}
	_, err = service.Upload(ctx, tenant, user, "nochmal.xml", raw)
	mustFail(t, "dieselbe Datei", err)
	_, err = service.Upload(ctx, uuid.New(), user, "andere Firma.xml", raw)
	must(t, err)

	other := uuid.New()
	for what, call := range map[string]func() error{
		"Ansehen": func() error { _, err := service.GetByID(ctx, invoice.ID, other); return err },
		"Laden":   func() error { _, err := service.Download(ctx, invoice.ID, other); return err },
		"Übernehmen": func() error {
			_, err := service.Adopt(ctx, invoice.ID, other, user, application.AdoptInput{})
			return err
		},
		"Löschen": func() error { return service.Delete(ctx, invoice.ID, other) },
		"fremde Kat.": func() error {
			id := uuid.NewString()
			_, err := service.Adopt(ctx, invoice.ID, tenant, user, application.AdoptInput{CategoryID: &id})
			return err
		},
	} {
		mustFail(t, what, call())
	}

	// Zwei gleichzeitige Klicks ergeben genau eine Übernahme.
	var wait sync.WaitGroup
	var succeeded atomic.Int32
	for range 6 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := service.Adopt(ctx, invoice.ID, tenant, user, application.AdoptInput{}); err == nil {
				succeeded.Add(1)
			}
		}()
	}
	wait.Wait()
	invoice, err = service.GetByID(ctx, invoice.ID, tenant)
	must(t, err)
	if succeeded.Load() != 1 || len(invoice.ExpenseIDs) != 2 {
		t.Fatalf("%d Übernahmen, Ausgaben %v", succeeded.Load(), invoice.ExpenseIDs)
	}
	var gross, vat int64
	for _, id := range invoice.ExpenseIDs {
		expense, err := expenses.GetByID(ctx, id, tenant)
		must(t, err)
		gross, vat = gross+expense.Amount, vat+expense.VATAmount
		if expense.Vendor != "Lieferant GmbH" || expense.VendorIBAN != "DE02120300000000202051" || expense.ReceiptCount != 1 || expense.Status != domain.StatusPending || !strings.Contains(expense.Description, "% USt.") {
			t.Fatalf("Ausgabe: %+v", expense)
		}
		list, err := receipts.ListReceipts(ctx, id, tenant)
		must(t, err)
		file, err := receipts.Download(ctx, list[0].ID, id, tenant)
		must(t, err)
		if !bytes.Equal(file.Content, raw) || file.MimeType != "application/xml" {
			t.Fatal("Originaldatei fehlt am Beleg")
		}
	}
	if gross != 14635 || vat != 2135 {
		t.Fatalf("Brutto %d, Steuer %d", gross, vat)
	}

	mustFail(t, "Löschen trotz Ausgaben", service.Delete(ctx, invoice.ID, tenant))
	for _, id := range invoice.ExpenseIDs {
		must(t, expenses.Delete(ctx, id, tenant))
	}
	must(t, service.Delete(ctx, invoice.ID, tenant))
	list, total, err := service.List(ctx, tenant, 1, 20)
	must(t, err)
	if total != 0 || len(list) != 0 {
		t.Fatal("nicht gelöscht")
	}
}

// Nach dem Storno darf neu übernommen werden, das Original bleibt aber erhalten.
func TestIncomingAfterCancelledExpenses(t *testing.T) {
	ctx, pool, tenant, user := context.Background(), migrated(t), uuid.New(), uuid.New()
	expenses := application.NewExpenseService(NewExpenseRepo(pool), NewCategoryRepo(pool), zerolog.Nop())
	service := application.NewIncomingService(NewIncomingRepo(pool), expenses, zerolog.Nop())
	invoice, err := service.Upload(ctx, tenant, user, "rechnung.xml", sampleInvoice(t, "ubl-rechnung.xml"))
	must(t, err)
	_, err = pool.Exec(ctx, `UPDATE incoming_invoices SET gross=1 WHERE id=$1`, invoice.ID)
	mustFail(t, "Original ändern", err)
	invoice, err = service.Adopt(ctx, invoice.ID, tenant, user, application.AdoptInput{})
	must(t, err)
	booked := len(invoice.ExpenseIDs)
	for _, id := range invoice.ExpenseIDs {
		_, err = expenses.Approve(ctx, id, tenant, user)
		must(t, err)
		_, err = expenses.Cancel(ctx, id, tenant, user, "Falsches Projekt")
		must(t, err)
	}
	mustFail(t, "Original trotz stornierter Ausgaben löschen", service.Delete(ctx, invoice.ID, tenant))
	_, err = pool.Exec(ctx, `DELETE FROM incoming_invoices WHERE id=$1`, invoice.ID)
	mustFail(t, "Original in der Datenbank löschen", err)
	invoice, err = service.Adopt(ctx, invoice.ID, tenant, user, application.AdoptInput{})
	must(t, err)
	if booked == 0 || len(invoice.ExpenseIDs) != booked {
		t.Fatalf("erneute Übernahme: %v", invoice.ExpenseIDs)
	}
}

func TestIncomingCreditNoteAndDuplicates(t *testing.T) {
	ctx, pool, tenant, user := context.Background(), migrated(t), uuid.New(), uuid.New()
	expenses := application.NewExpenseService(NewExpenseRepo(pool), NewCategoryRepo(pool), zerolog.Nop())
	service := application.NewIncomingService(NewIncomingRepo(pool), expenses, zerolog.Nop())
	credit, err := service.Upload(ctx, tenant, user, "gutschrift.xml", sampleInvoice(t, "ubl-gutschrift.xml"))
	must(t, err)
	if credit.Blocked == "" {
		t.Fatal("Gutschrift darf nicht übernommen werden")
	}
	_, err = service.Adopt(ctx, credit.ID, tenant, user, application.AdoptInput{})
	mustFail(t, "Gutschrift übernehmen", err)

	number, vendor, amount := "L-2026-17", "lieferant gmbh", int64(14635)
	_, err = expenses.Create(ctx, tenant, user, application.ExpenseInput{Description: &number, Amount: &amount, ReceiptNumber: &number, Vendor: &vendor})
	must(t, err)
	invoice, err := service.Upload(ctx, tenant, user, "rechnung.xml", sampleInvoice(t, "ubl-rechnung.xml"))
	must(t, err)
	if invoice.Duplicates != 1 {
		t.Fatalf("schon erfasste Rechnung nicht erkannt: %+v", invoice)
	}
}
