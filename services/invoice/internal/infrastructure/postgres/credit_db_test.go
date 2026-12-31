package postgres

import (
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func (c finalCase) invoice(change func(*application.CreateInvoiceRequest), items ...application.ItemRequest) *domain.Invoice {
	c.Helper()
	request := c.request(items...)
	if change != nil {
		change(&request)
	}
	return c.finalize(c.create(request).ID)
}

func (c finalCase) reload(id uuid.UUID) *domain.Invoice {
	c.Helper()
	inv, err := c.service.GetByID(c.ctx, id, c.tenant)
	must(c.T, err)
	return inv
}

// Gutschriften in Teilen heben die Rechnung auf den Cent auf, auch bei Rabatt und zwei Sätzen.
func TestCreditNotesNeverExceedTheInvoice(t *testing.T) {
	c := newFinalCase(t)
	inv := c.invoice(func(r *application.CreateInvoiceRequest) { r.DiscountPct = 333 }, line(3333, 1900), line(1111, 700))

	draft, err := c.service.CreateCreditNote(c.ctx, inv.ID, c.tenant)
	must(t, err)
	if draft.TotalGross != inv.TotalGross || *draft.OriginalInvoiceID != inv.ID || draft.Status != domain.StatusDraft {
		t.Fatalf("Vorschlag: %+v", draft)
	}
	var wait sync.WaitGroup
	for range 5 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if again, err := c.service.CreateCreditNote(c.ctx, inv.ID, c.tenant); err != nil || again.ID != draft.ID {
				t.Errorf("zweiter Klick: %v %v", again, err)
			}
		}()
	}
	wait.Wait()

	none := int64(0)
	for _, items := range [][]application.ItemRequest{{line(3223, 1900)}, {line(100, 0)}, {line(1, 1900), line(1075, 700)}} {
		_, err = c.service.Update(c.ctx, draft.ID, c.tenant, application.UpdateInvoiceRequest{Items: &items, DiscountPct: &none})
		expectConflict(t, "zu viel gutgeschrieben", "höchstens noch", err)
	}
	// Viele kleine Gutschriften runden die Steuer jeweils auf; zusammen darf nie mehr als die Rechnung herauskommen.
	part := []application.ItemRequest{line(803, 1900), line(8, 700)}
	_, err = c.service.Update(c.ctx, draft.ID, c.tenant, application.UpdateInvoiceRequest{Items: &part, DiscountPct: &none})
	must(t, err)
	sum := c.finalize(draft.ID).TotalGross
	for range 3 {
		sum += credited(t, c.service, c.tenant, inv.ID, part...).TotalGross
	}
	if got := c.reload(inv.ID); got.AmountCredited != sum || got.Remaining() != inv.TotalGross-sum || got.Status != domain.StatusFinalized {
		t.Fatalf("Zwischenstand: %+v, Summe %d", got, sum)
	}
	last := credited(t, c.service, c.tenant, inv.ID)
	if got := c.reload(inv.ID); sum+last.TotalGross != inv.TotalGross || got.Remaining() != 0 || got.Status != domain.StatusPaid {
		t.Fatalf("Gutschriften %d von %d, Status %s", sum+last.TotalGross, inv.TotalGross, got.Status)
	}
	if got := c.stats(); got != [3]int64{} {
		t.Fatalf("Umsatz nach voller Gutschrift: %v", got)
	}
	_, err = c.service.CreateCreditNote(c.ctx, inv.ID, c.tenant)
	expectConflict(t, "nichts mehr übrig", "bereits alles gutgeschrieben", err)
	_, err = c.service.CreateReversal(c.ctx, inv.ID, c.tenant, "Fehler", "")
	expectConflict(t, "Storno nach Gutschrift", "Gutschrift", err)

	// Das Storno der letzten Gutschrift macht ihren Betrag wieder offen.
	_, err = c.service.CreateReversal(c.ctx, last.ID, c.tenant, "Fehler", "")
	must(t, err)
	if got := c.reload(inv.ID); got.Remaining() != last.TotalGross || got.Status == domain.StatusPaid {
		t.Fatalf("nach Storno der Gutschrift: %+v", got)
	}
}

// Offener Betrag, Zahlung und Mahnung rechnen die Gutschrift an.
func TestCreditReducesOpenAmount(t *testing.T) {
	c := newFinalCase(t)
	inv := c.invoice(func(r *application.CreateInvoiceRequest) { r.InvoiceDate, r.DueDate = "2026-01-05", "2026-01-15" }, line(10000, 1900))
	credit := credited(t, c.service, c.tenant, inv.ID, line(4000, 1900))
	dunning := application.NewDunningService(c.store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	overdue, err := dunning.GetOverdueInvoices(c.ctx, c.tenant)
	must(t, err)
	if len(overdue) != 1 || overdue[0].Invoice.Remaining() != 7140 {
		t.Fatalf("überfällig: %+v", overdue)
	}
	customers, err := c.service.CustomerReport(c.ctx, c.tenant, "2026-01-01", application.Today())
	must(t, err)
	if len(customers) != 1 || customers[0].Open != 7140 || customers[0].InvoicedNet != 6000 {
		t.Fatalf("Kunde: %+v", customers)
	}
	_, err = c.service.AddPayment(c.ctx, inv.ID, c.tenant, application.AddPaymentRequest{Amount: 7141})
	mustFail(t, "mehr als offen", err)
	_, err = c.service.AddPayment(c.ctx, inv.ID, c.tenant, application.AddPaymentRequest{Amount: 7140})
	must(t, err)
	if got := c.reload(inv.ID); got.Status != domain.StatusPaid {
		t.Fatalf("Status %s", got.Status)
	}
	if overdue, err = dunning.GetOverdueInvoices(c.ctx, c.tenant); err != nil || len(overdue) != 0 {
		t.Fatalf("noch überfällig: %+v %v", overdue, err)
	}
	for _, id := range []uuid.UUID{inv.ID, credit.ID} {
		related, err := c.service.Related(c.ctx, id, c.tenant)
		must(t, err)
		if len(related) != 1 {
			t.Fatalf("Verknüpfung fehlt: %+v", related)
		}
	}
}

func TestCreditNoteNeedsAnInvoice(t *testing.T) {
	c := newFinalCase(t)
	request := c.request(line(1000, 1900))
	request.InvoiceType = domain.InvoiceTypeCreditNote
	_, err := c.service.Create(c.ctx, c.tenant, request)
	expectConflict(t, "freie Gutschrift", "Gutschrift erstellen", err)
	draft := c.create(c.request(line(1000, 1900)))
	_, err = c.service.CreateCreditNote(c.ctx, draft.ID, c.tenant)
	expectConflict(t, "Gutschrift zum Entwurf", "abgeschlossenen", err)
	inv := c.finalize(draft.ID)
	_, err = c.service.CreateCreditNote(c.ctx, inv.ID, uuid.New())
	mustFail(t, "fremde Firma", err)
	credit, err := c.service.CreateCreditNote(c.ctx, inv.ID, c.tenant)
	must(t, err)
	_, err = c.service.Update(c.ctx, credit.ID, c.tenant, application.UpdateInvoiceRequest{Kleinunternehmer: ptr(true)})
	expectConflict(t, "andere Steuerregel", "Steuerregel", err)
	// Die Rechnung wird storniert, bevor der Gutschriftentwurf abgeschlossen ist.
	_, err = c.service.CreateReversal(c.ctx, inv.ID, c.tenant, "Fehler", "")
	must(t, err)
	_, err = c.service.Finalize(c.ctx, credit.ID, c.tenant, "")
	expectConflict(t, "Gutschrift zur stornierten Rechnung", "nicht stornierten", err)
}

// Auch die Schlussrechnung lässt sich gutschreiben, höchstens bis zu ihrem Rest.
func TestCreditNoteForFinalInvoice(t *testing.T) {
	c := newFinalCase(t)
	base := c.create(c.request(line(3333, 1900), line(777, 700)))
	c.partial(base.ID, 50)
	final := c.finalize(c.final(base.ID).ID)
	credit := credited(t, c.service, c.tenant, final.ID)
	if credit.TotalNet != final.TotalNet || credit.TotalVat != final.TotalVat {
		t.Fatalf("Gutschrift %d/%d statt %d/%d", credit.TotalNet, credit.TotalVat, final.TotalNet, final.TotalVat)
	}
	if got := c.reload(final.ID); got.Remaining() != 0 {
		t.Fatalf("offen: %d", got.Remaining())
	}
}

func ptr[T any](value T) *T { return &value }
