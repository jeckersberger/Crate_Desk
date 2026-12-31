package postgres

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type depositCase struct {
	*discountCase
	deposits *application.DepositService
	user     uuid.UUID
}

func newDepositCase(t *testing.T) *depositCase {
	t.Helper()
	c := &depositCase{discountCase: newDiscountCase(t), user: uuid.New()}
	c.deposits = application.NewDepositService(c.store, &company{"Testfirma"}, application.NewDesigner(c.store, &details{}, zerolog.Nop()), zerolog.Nop())
	return c
}

func (c *depositCase) create(amount int64) *domain.Deposit {
	c.t.Helper()
	deposit, err := c.deposits.Create(c.ctx, c.tenant, c.user, application.CreateDepositRequest{ProjectID: uuid.New(), Amount: amount}, "")
	must(c.t, err)
	return deposit
}

func (c *depositCase) move(id uuid.UUID, req application.DepositMovementRequest) (*domain.Deposit, error) {
	return c.deposits.Move(c.ctx, id, c.tenant, c.user, req)
}

func (c *depositCase) receive(id uuid.UUID, amount int64) *domain.Deposit {
	c.t.Helper()
	deposit, err := c.move(id, application.DepositMovementRequest{Kind: domain.DepositReceived, Amount: amount, Method: "cash"})
	must(c.t, err)
	return deposit
}

// projectInvoice stellt eine Rechnung über 119,00 zum Projekt der Kaution.
func (c *depositCase) projectInvoice(project uuid.UUID) *domain.Invoice {
	c.t.Helper()
	req := draftRequest(line(100_00, 1900))
	req.ProjectID, req.InvoiceDate, req.DueDate = &project, application.Today(), date(14)
	draft, err := c.invoices.Create(c.ctx, c.tenant, req)
	must(c.t, err)
	inv, err := c.invoices.Finalize(c.ctx, draft.ID, c.tenant, "")
	must(c.t, err)
	return inv
}

func expect(t *testing.T, d *domain.Deposit, status string, received, returned, retained, offset, held int64) {
	t.Helper()
	if d.Status != status || d.Received != received || d.Returned != returned || d.Retained != retained || d.Offset != offset || d.Held != held {
		t.Fatalf("erwartet %s %d/%d/%d/%d verwahrt %d, erhalten %s %d/%d/%d/%d verwahrt %d", status, received, returned, retained, offset, held, d.Status, d.Received, d.Returned, d.Retained, d.Offset, d.Held)
	}
}

func TestDepositFromReceiptToSettlement(t *testing.T) {
	c := newDepositCase(t)
	d := c.create(500_00)
	expect(t, d, domain.DepositOpen, 0, 0, 0, 0, 0)
	expect(t, c.receive(d.ID, 200_00), domain.DepositPartial, 200_00, 0, 0, 0, 200_00)
	for name, req := range map[string]application.DepositMovementRequest{
		"mehr als vereinbart":  {Kind: domain.DepositReceived, Amount: 300_01, Method: "cash"},
		"mehr als verwahrt":    {Kind: domain.DepositReturned, Amount: 200_01, Method: "cash"},
		"Einbehalt ohne Grund": {Kind: domain.DepositRetained, Amount: 1},
		"unbekannte Zahlart":   {Kind: domain.DepositReceived, Amount: 1, Method: "deposit"},
		"morgen":               {Kind: domain.DepositReceived, Amount: 1, Method: "cash", Date: date(2)},
		"vor dem Eingang":      {Kind: domain.DepositReturned, Amount: 1, Method: "cash", Date: date(-3)},
		"unbekannte Art":       {Kind: "refund", Amount: 1},
		"negativ":              {Kind: domain.DepositReceived, Amount: -1, Method: "cash"},
	} {
		_, err := c.move(d.ID, req)
		mustFail(t, name, err)
	}
	expect(t, c.receive(d.ID, 300_00), domain.DepositHeld, 500_00, 0, 0, 0, 500_00)

	inv := c.projectInvoice(d.ProjectID)
	before := c.stats()
	d, err := c.move(d.ID, application.DepositMovementRequest{Kind: domain.DepositOffset, Amount: 119_00, InvoiceID: &inv.ID})
	must(t, err)
	if paid := c.read(inv.ID); paid.Status != domain.StatusPaid || paid.AmountPaid != 119_00 {
		t.Fatalf("Rechnung nicht bezahlt: %+v", paid)
	}
	if after := c.stats(); after.Received-before.Received != 119_00 || after.InvoicedGross != before.InvoicedGross {
		t.Fatalf("Nur die Verrechnung zählt als Eingang: %+v", after)
	}
	d, err = c.move(d.ID, application.DepositMovementRequest{Kind: domain.DepositRetained, Amount: 31_00, Reason: "Stativ verbogen"})
	must(t, err)
	d, err = c.move(d.ID, application.DepositMovementRequest{Kind: domain.DepositReturned, Amount: 350_00, Method: "bank_transfer"})
	must(t, err)
	expect(t, d, domain.DepositSettled, 500_00, 350_00, 31_00, 119_00, 0)
	if len(d.Movements) != 5 || d.Movements[2].InvoiceNumber != inv.InvoiceNumber {
		t.Fatalf("Bewegungen: %+v", d.Movements)
	}
	retained, err := c.deposits.Retained(c.ctx, c.tenant, application.Today(), application.Today())
	must(t, err)
	if len(retained) != 1 || retained[0].Amount != 31_00 || retained[0].Reason != "Stativ verbogen" || retained[0].CustomerName != "Kunde GmbH" {
		t.Fatalf("einbehalten: %+v", retained)
	}
	if export := c.export(); strings.Contains(export, "Kaution") || strings.Contains(export, "500,00") {
		t.Fatalf("Die Kaution gehört nicht in den Umsatzexport:\n%s", export)
	}
}

func TestDepositReversals(t *testing.T) {
	c := newDepositCase(t)
	d := c.create(200_00)
	d = c.receive(d.ID, 200_00)
	received := d.Movements[0].ID
	inv := c.projectInvoice(d.ProjectID)
	d, err := c.move(d.ID, application.DepositMovementRequest{Kind: domain.DepositOffset, Amount: 100_00, InvoiceID: &inv.ID})
	must(t, err)
	payments, err := c.invoices.ListPayments(c.ctx, inv.ID, c.tenant)
	must(t, err)
	_, err = c.invoices.ReversePayment(c.ctx, inv.ID, payments[0].ID, c.tenant, "falsch", "")
	mustFail(t, "Storno an der Rechnung vorbei an der Kaution", err)
	reverse := func(id uuid.UUID, reason string) (*domain.Deposit, error) {
		return c.deposits.Reverse(c.ctx, d.ID, id, c.tenant, c.user, reason)
	}
	_, err = reverse(received, "verzählt")
	mustFail(t, "Eingang ist teilweise verrechnet", err)
	_, err = reverse(d.Movements[1].ID, " ")
	mustFail(t, "ohne Grund", err)
	d, err = reverse(d.Movements[1].ID, "falsche Rechnung")
	must(t, err)
	expect(t, d, domain.DepositHeld, 200_00, 0, 0, 0, 200_00)
	if open := c.read(inv.ID); open.AmountPaid != 0 || open.Remaining() != 119_00 {
		t.Fatalf("Rechnung nach der Rücknahme: %+v", open)
	}
	_, err = reverse(d.Movements[1].ID, "nochmal")
	mustFail(t, "doppelt", err)
	_, err = reverse(d.Movements[2].ID, "Gegenbuchung")
	mustFail(t, "Gegenbuchung stornieren", err)
	d, err = reverse(received, "verzählt")
	must(t, err)
	expect(t, d, domain.DepositOpen, 0, 0, 0, 0, 0)
	mustFail(t, "Löschen mit Buchungen", c.deposits.Delete(c.ctx, d.ID, c.tenant))
	for _, sql := range []string{`UPDATE deposit_movements SET amount=1`, `DELETE FROM deposit_movements`} {
		_, err = c.store.pool.Exec(c.ctx, sql)
		mustFail(t, sql, err)
	}
}

func TestDepositOffsetOfCancelledInvoiceComesBack(t *testing.T) {
	c := newDepositCase(t)
	d := c.create(119_00)
	d = c.receive(d.ID, 119_00)
	inv := c.projectInvoice(d.ProjectID)
	d, err := c.move(d.ID, application.DepositMovementRequest{Kind: domain.DepositOffset, Amount: 119_00, InvoiceID: &inv.ID})
	must(t, err)
	_, err = c.invoices.CreateReversal(c.ctx, inv.ID, c.tenant, "Auftrag geplatzt", "")
	must(t, err)
	d, err = c.deposits.Reverse(c.ctx, d.ID, d.Movements[1].ID, c.tenant, c.user, "Rechnung storniert")
	must(t, err)
	expect(t, d, domain.DepositHeld, 119_00, 0, 0, 0, 119_00)
	if cancelled := c.read(inv.ID); cancelled.Status != domain.StatusCancelled || cancelled.AmountPaid != 0 {
		t.Fatalf("stornierte Rechnung: %+v", cancelled)
	}
}

func TestDepositAgreement(t *testing.T) {
	c := newDepositCase(t)
	d := c.create(100_00)
	_, err := c.deposits.Create(c.ctx, c.tenant, c.user, application.CreateDepositRequest{ProjectID: d.ProjectID, Amount: 1}, "")
	mustFail(t, "zweite Kaution", err)
	amount, note := int64(150_00), "wegen Lichtpult"
	d, err = c.deposits.Update(c.ctx, d.ID, c.tenant, application.UpdateDepositRequest{Amount: &amount, Note: &note})
	must(t, err)
	if d.Amount != amount || d.Note != note {
		t.Fatalf("Änderung: %+v", d)
	}
	c.receive(d.ID, 120_00)
	amount = 119_99
	_, err = c.deposits.Update(c.ctx, d.ID, c.tenant, application.UpdateDepositRequest{Amount: &amount})
	mustFail(t, "unter dem Erhaltenen", err)
	other := c.create(80_00)
	summary, err := c.deposits.Summary(c.ctx, c.tenant)
	must(t, err)
	if *summary != (domain.DepositSummary{Held: 120_00, HeldCount: 1, Expected: 110_00, ExpectedCount: 2}) {
		t.Fatalf("Summen: %+v", summary)
	}
	for state, want := range map[string]int64{"": 2, "active": 2, domain.DepositOpen: 1, domain.DepositPartial: 1, domain.DepositHeld: 0, domain.DepositSettled: 0} {
		_, total, err := c.deposits.List(c.ctx, c.tenant, domain.DepositFilter{Page: 1, PerPage: 10, State: state})
		must(t, err)
		if total != want {
			t.Fatalf("Filter %q: %d statt %d", state, total, want)
		}
	}
	_, total, err := c.deposits.List(c.ctx, uuid.New(), domain.DepositFilter{Page: 1, PerPage: 10})
	must(t, err)
	_, foreign := c.deposits.Move(c.ctx, other.ID, uuid.New(), c.user, application.DepositMovementRequest{Kind: domain.DepositReceived, Amount: 1, Method: "cash"})
	mustFail(t, "fremde Firma", foreign)
	if total != 0 {
		t.Fatal("Fremde Firma sieht Kautionen")
	}
	must(t, c.deposits.Delete(c.ctx, other.ID, c.tenant))
}

func TestDepositRefusesForeignInvoice(t *testing.T) {
	c := newDepositCase(t)
	d := c.create(50_00)
	c.receive(d.ID, 50_00)
	inv := c.projectInvoice(uuid.New())
	_, err := c.move(d.ID, application.DepositMovementRequest{Kind: domain.DepositOffset, Amount: 10_00, InvoiceID: &inv.ID})
	mustFail(t, "Rechnung eines anderen Kunden", err)
}

func TestDepositParallelReturns(t *testing.T) {
	c := newDepositCase(t)
	d := c.create(100_00)
	c.receive(d.ID, 100_00)
	var group sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		group.Add(1)
		go func() {
			defer group.Done()
			_, errs[i] = c.move(d.ID, application.DepositMovementRequest{Kind: domain.DepositReturned, Amount: 100_00, Method: "cash"})
		}()
	}
	group.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		}
	}
	deposits, _, err := c.deposits.List(c.ctx, c.tenant, domain.DepositFilter{Page: 1, PerPage: 10})
	must(t, err)
	if done != 1 || deposits[0].Held != 0 {
		t.Fatalf("%d Rückzahlungen, verwahrt %d", done, deposits[0].Held)
	}
}

func TestDepositReceiptIsKept(t *testing.T) {
	c := newDepositCase(t)
	d := c.create(100_00)
	d = c.receive(d.ID, 100_00)
	var group sync.WaitGroup
	receipts := make([]*domain.DepositReceipt, 4)
	for i := range receipts {
		group.Add(1)
		go func() {
			defer group.Done()
			receipts[i], _ = c.deposits.Receipt(context.Background(), d.ID, d.Movements[0].ID, c.tenant, "")
		}()
	}
	group.Wait()
	for _, receipt := range receipts {
		if receipt == nil || !strings.HasPrefix(receipt.Number, "KQ-") || !strings.HasSuffix(receipt.Number, "-00001") || !bytes.HasPrefix(receipt.PDF, []byte("%PDF")) || !bytes.Equal(receipt.PDF, receipts[0].PDF) {
			t.Fatalf("Quittung: %+v", receipt)
		}
	}
	d, err := c.deposits.Reverse(c.ctx, d.ID, d.Movements[0].ID, c.tenant, c.user, "Irrtum")
	must(t, err)
	_, err = c.deposits.Receipt(c.ctx, d.ID, d.Movements[1].ID, c.tenant, "")
	mustFail(t, "Quittung zur Gegenbuchung", err)
}

func TestQuoteDeposit(t *testing.T) {
	c := newDepositCase(t)
	quotes := application.NewQuoteService(c.store, &company{"Testfirma"}, mailer{}, "", zerolog.Nop())
	q, err := quotes.Create(c.ctx, c.tenant, application.CreateQuoteRequest{CustomerName: "Kundin", Deposit: 250_00, Items: []application.ItemRequest{line(100_00, 1900)}})
	must(t, err)
	deposit := int64(300_00)
	_, err = quotes.Update(c.ctx, q.ID, c.tenant, application.UpdateQuoteRequest{Deposit: &deposit})
	must(t, err)
	q, err = quotes.GetByID(c.ctx, q.ID, c.tenant)
	must(t, err)
	if q.Deposit != deposit || q.TotalGross != 119_00 {
		t.Fatalf("Kaution im Angebot: %+v", q)
	}
	deposit = -1
	_, err = quotes.Update(c.ctx, q.ID, c.tenant, application.UpdateQuoteRequest{Deposit: &deposit})
	mustFail(t, "negative Kaution", err)
}
