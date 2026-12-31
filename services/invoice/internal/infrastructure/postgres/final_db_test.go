package postgres

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type finalCase struct {
	*testing.T
	ctx     context.Context
	store   *Store
	service *application.InvoiceService
	tenant  uuid.UUID
	project uuid.UUID
}

func newFinalCase(t *testing.T) finalCase {
	store := NewStore(migrated(t))
	return finalCase{t, context.Background(), store, application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop()), uuid.New(), uuid.New()}
}

func (c finalCase) request(items ...application.ItemRequest) application.CreateInvoiceRequest {
	request := draftRequest(items...)
	request.ProjectID, request.InvoiceDate, request.DueDate = &c.project, application.Today(), application.Today()
	return request
}

func (c finalCase) create(request application.CreateInvoiceRequest) *domain.Invoice {
	c.Helper()
	draft, err := c.service.Create(c.ctx, c.tenant, request)
	must(c.T, err)
	return draft
}

func (c finalCase) finalize(id uuid.UUID) *domain.Invoice {
	c.Helper()
	inv, err := c.service.Finalize(c.ctx, id, c.tenant, "")
	must(c.T, err)
	return inv
}

func (c finalCase) partial(base uuid.UUID, percentage int) *domain.Invoice {
	c.Helper()
	draft, err := c.service.CreatePartialInvoice(c.ctx, base, c.tenant, percentage)
	must(c.T, err)
	return c.finalize(draft.ID)
}

func (c finalCase) final(base uuid.UUID) *domain.Invoice {
	c.Helper()
	draft, err := c.service.CreateFinalInvoice(c.ctx, base, c.tenant)
	must(c.T, err)
	return draft
}

func (c finalCase) stats() [3]int64 {
	c.Helper()
	stats, err := c.service.Stats(c.ctx, c.tenant, domain.StatsFilter{From: application.Today(), To: application.Today()})
	must(c.T, err)
	return [3]int64{stats.InvoicedNet, stats.InvoicedVat, stats.InvoicedGross}
}

func expectConflict(t *testing.T, what, part string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("%s: Meldung mit %q erwartet, erhalten: %v", what, part, err)
	}
}

// Alle Belege eines Auftrags ergeben zusammen auf den Cent die volle Leistung, je Steuersatz.
func TestFinalInvoiceSettlesToTheCent(t *testing.T) {
	c := newFinalCase(t)
	odd := []application.ItemRequest{line(3333, 1900), line(1111, 700), {Description: "Technik", Quantity: domain.Whole(7), UnitPrice: 333, VatRate: rate(1900), DiscountPct: 333}, line(77, 700)}
	for name, tt := range map[string]struct {
		shares []int
		change func(*application.CreateInvoiceRequest)
	}{
		"ein Abschlag":     {[]int{33}, nil},
		"drei Abschläge":   {[]int{17, 23, 31}, nil},
		"Rabatt":           {[]int{33, 33}, func(r *application.CreateInvoiceRequest) { r.DiscountPct = 1250 }},
		"hundert Prozent":  {[]int{33, 33, 34}, nil},
		"ein Abschlag 100": {[]int{100}, nil},
		"Kleinunternehmer": {[]int{50}, func(r *application.CreateInvoiceRequest) { r.Kleinunternehmer = true }},
		"Reverse Charge": {[]int{50}, func(r *application.CreateInvoiceRequest) {
			r.IsReverseCharge, r.CustomerVatID, r.CustomerAddress = true, "CHE-123.456.788", "Weg 1\n8000 Zürich\nSchweiz"
		}},
	} {
		t.Run(name, func(t *testing.T) {
			c := finalCase{t, c.ctx, c.store, c.service, uuid.New(), uuid.New()}
			request := c.request(odd...)
			if tt.change != nil {
				tt.change(&request)
			}
			base := c.create(request)
			paid := [3]int64{}
			for _, share := range tt.shares {
				partial := c.partial(base.ID, share)
				paid[0], paid[1], paid[2] = paid[0]+partial.TotalNet, paid[1]+partial.TotalVat, paid[2]+partial.TotalGross
			}
			final := c.finalize(c.final(base.ID).ID)
			if final.TotalNet+paid[0] != base.TotalNet || final.TotalVat+paid[1] != base.TotalVat || final.TotalGross+paid[2] != base.TotalGross {
				t.Fatalf("Rest %d/%d/%d + Abschläge %v ist nicht %d/%d/%d", final.TotalNet, final.TotalVat, final.TotalGross, paid, base.TotalNet, base.TotalVat, base.TotalGross)
			}
			if len(final.Deductions) != len(tt.shares) || !strings.HasPrefix(final.InvoiceNumber, "SR-") {
				t.Fatalf("Abzüge %+v, Nummer %s", final.Deductions, final.InvoiceNumber)
			}
			if got, want := c.stats(), [3]int64{base.TotalNet, base.TotalVat, base.TotalGross}; got != want {
				t.Fatalf("Umsatz %v statt %v", got, want)
			}
			if sum := shareSum(tt.shares); sum == 100 && final.TotalNet != 0 {
				t.Fatalf("nach 100 %% bleibt ein Netto von %d", final.TotalNet)
			}
			// Der Storno hebt genau den Rest auf, die Abschläge gelten weiter.
			reversal, err := c.service.CreateReversal(c.ctx, final.ID, c.tenant, "Fehler", "")
			must(t, err)
			if reversal.TotalNet != -final.TotalNet || reversal.TotalVat != -final.TotalVat {
				t.Fatalf("Storno %+v", reversal)
			}
			if got := c.stats(); got != paid {
				t.Fatalf("nach Storno %v statt %v", got, paid)
			}
			// Danach ist eine neue Schlussrechnung mit demselben Rest möglich.
			if again := c.final(base.ID); again.ID == final.ID || again.TotalGross != final.TotalGross {
				t.Fatalf("neue Schlussrechnung: %+v", again)
			}
		})
	}
}

func shareSum(shares []int) (sum int) {
	for _, share := range shares {
		sum += share
	}
	return sum
}

func TestFinalInvoiceSkipsCancelledAdvances(t *testing.T) {
	c := newFinalCase(t)
	base := c.create(c.request(line(100000, 1900)))
	_, err := c.service.CreateFinalInvoice(c.ctx, base.ID, c.tenant)
	expectConflict(t, "ohne Abschlag", "keine abgeschlossene", err)
	cancelled, kept := c.partial(base.ID, 30), c.partial(base.ID, 20)
	_, err = c.service.CreateReversal(c.ctx, cancelled.ID, c.tenant, "Falsch", "")
	must(t, err)
	open, err := c.service.CreatePartialInvoice(c.ctx, base.ID, c.tenant, 10)
	must(t, err)
	_, err = c.service.CreateFinalInvoice(c.ctx, base.ID, c.tenant)
	expectConflict(t, "offener Entwurf", "als Entwurf", err)
	must(t, c.service.Delete(c.ctx, open.ID, c.tenant))

	draft := c.final(base.ID)
	if len(draft.Deductions) != 1 || *draft.Deductions[0].InvoiceID != kept.ID || draft.TotalNet != 80000 || draft.TotalVat != 15200 {
		t.Fatalf("Schlussrechnung: %+v", draft)
	}
	_, err = c.service.CreateFinalInvoice(c.ctx, base.ID, uuid.New())
	mustFail(t, "fremde Firma", err)

	// Doppelte Klicks, auch gleichzeitig, ergeben denselben Entwurf.
	var wait sync.WaitGroup
	for range 6 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if again, err := c.service.CreateFinalInvoice(c.ctx, base.ID, c.tenant); err != nil || again.ID != draft.ID {
				t.Errorf("zweiter Klick: %v %v", again, err)
			}
		}()
	}
	wait.Wait()
	_, err = c.store.pool.Exec(c.ctx, `INSERT INTO invoices (tenant_id,invoice_type,status,customer_name,invoice_date,original_invoice_id) VALUES ($1,'final','draft','x',CURRENT_DATE,$2)`, c.tenant, base.ID)
	mustFail(t, "zweite Schlussrechnung in der Datenbank", err)

	// Vor dem Abschluss geänderte Abschläge fallen auf und werden neu berechnet.
	_, err = c.service.CreateReversal(c.ctx, kept.ID, c.tenant, "Falsch", "")
	must(t, err)
	_, err = c.service.Finalize(c.ctx, draft.ID, c.tenant, "")
	expectConflict(t, "geänderte Abschläge", "haben sich geändert", err)
	refreshed, err := c.service.GetByID(c.ctx, draft.ID, c.tenant)
	must(t, err)
	if refreshed.TotalNet != 100000 || len(refreshed.Deductions) != 0 {
		t.Fatalf("nicht neu berechnet: %+v", refreshed)
	}
}

func TestFinalInvoiceProtectsDeductedAdvances(t *testing.T) {
	c := newFinalCase(t)
	base := c.create(c.request(line(100000, 1900)))
	advance := c.partial(base.ID, 40)
	credited(t, c.service, c.tenant, advance.ID, line(10000, 1900))
	final := c.finalize(c.final(base.ID).ID)
	// Abschlag 400 €, davon 100 € gutgeschrieben: Es bleiben 700 € zu berechnen.
	if final.TotalNet != 70000 || final.TotalVat != 13300 || len(final.Deductions) != 2 {
		t.Fatalf("Abschlag mit Gutschrift: %+v", final)
	}
	if got := c.stats(); got != [3]int64{100000, 19000, 119000} {
		t.Fatalf("Umsatz %v", got)
	}
	_, err := c.service.CreateReversal(c.ctx, advance.ID, c.tenant, "Falsch", "")
	expectConflict(t, "Storno des Abschlags", final.InvoiceNumber, err)
	_, err = c.service.CreateCreditNote(c.ctx, advance.ID, c.tenant)
	expectConflict(t, "Gutschrift zum Abschlag", final.InvoiceNumber, err)
	_, err = c.service.CreatePartialInvoice(c.ctx, base.ID, c.tenant, 5)
	expectConflict(t, "weitere Teilrechnung", "bereits eine Schlussrechnung", err)
	_, err = c.service.Finalize(c.ctx, base.ID, c.tenant, "")
	expectConflict(t, "Abschluss des Ausgangsentwurfs", "doppelt", err)
	_, err = c.service.CreateFinalInvoice(c.ctx, base.ID, c.tenant)
	expectConflict(t, "zweite Schlussrechnung", final.InvoiceNumber, err)
	for _, sql := range []string{`UPDATE invoices SET deductions=NULL WHERE id=$1`, `UPDATE invoices SET deductions='[]' WHERE id=$1`} {
		_, err := c.store.pool.Exec(c.ctx, sql, final.ID)
		mustFail(t, sql, err)
	}
	// Zahlung, offener Stand und Mahnung kennen nur den Rest.
	_, err = c.service.AddPayment(c.ctx, final.ID, c.tenant, application.AddPaymentRequest{Amount: 83301})
	mustFail(t, "mehr als der Rest", err)
	_, err = c.service.AddPayment(c.ctx, final.ID, c.tenant, application.AddPaymentRequest{Amount: 83300})
	must(t, err)
	if paid, err := c.service.GetByID(c.ctx, final.ID, c.tenant); err != nil || paid.Status != domain.StatusPaid {
		t.Fatalf("bezahlt: %+v %v", paid, err)
	}
	related, err := c.service.Related(c.ctx, final.ID, c.tenant)
	must(t, err)
	if len(related) != 3 { // Ausgangsentwurf, Abschlag, Gutschrift
		t.Fatalf("%d verknüpfte Belege", len(related))
	}
	related, err = c.service.Related(c.ctx, advance.ID, c.tenant)
	must(t, err)
	if len(related) != 3 { // Ausgangsentwurf, Gutschrift, Schlussrechnung
		t.Fatalf("%d verknüpfte Belege zum Abschlag", len(related))
	}
}

// Freie Abschlagsrechnungen im selben Projekt zählen zum Auftrag; ein anderer Kunde nicht.
func TestFinalInvoiceDeductsProjectAdvances(t *testing.T) {
	c := newFinalCase(t)
	advance := func(customer string, price, vat int64) *domain.Invoice {
		request := c.request(line(price, vat))
		request.InvoiceType, request.CustomerName = domain.InvoiceTypeAdvance, customer
		return c.finalize(c.create(request).ID)
	}
	first := advance("Kundin Müller", 20000, 1900)
	advance("Andere Firma", 5000, 1900)
	base := c.create(c.request(line(50000, 1900), line(10000, 700)))

	// Die volle Rechnung daneben hätte die Leistung doppelt berechnet.
	_, err := c.service.Finalize(c.ctx, base.ID, c.tenant, "")
	expectConflict(t, "volle Rechnung neben Abschlag", first.InvoiceNumber, err)
	advances, err := c.service.Advances(c.ctx, base.ID, c.tenant)
	must(t, err)
	if len(advances) != 1 || advances[0].Number != first.InvoiceNumber || advances[0].Open != 23800 || !advances[0].Own {
		t.Fatalf("Abschläge: %+v", advances)
	}
	final := c.finalize(c.final(base.ID).ID)
	if final.TotalNet != 40000 || final.TotalVat != 5700+700 {
		t.Fatalf("Rest: %+v", final)
	}
	// Eine andere Leistung im selben Projekt bleibt nach Bestätigung möglich; der Abschlag ist verbraucht.
	extra := c.create(c.request(line(1000, 1900)))
	c.finalize(extra.ID)

	other := newFinalCase(t)
	request := other.request(line(20000, 1900))
	request.InvoiceType = domain.InvoiceTypeAdvance
	other.finalize(other.create(request).ID)
	extra = other.create(other.request(line(1000, 1900)))
	_, err = other.service.Finalize(other.ctx, extra.ID, other.tenant, "")
	mustFail(t, "ohne Bestätigung", err)
	_, err = other.service.FinalizeWith(other.ctx, extra.ID, other.tenant, application.FinalizeRequest{SeparateService: true}, "")
	must(t, err)
}

func TestFinalInvoiceRefusesOtherTaxRule(t *testing.T) {
	c := newFinalCase(t)
	request := c.request(line(20000, 1900))
	request.InvoiceType = domain.InvoiceTypeAdvance
	c.finalize(c.create(request).ID)
	request = c.request(line(50000, 1900))
	request.Kleinunternehmer = true
	base := c.create(request)
	_, err := c.service.CreateFinalInvoice(c.ctx, base.ID, c.tenant)
	expectConflict(t, "Abschlag mit USt., Rechnung ohne", "Steuerregel", err)
}

// Zu hohe Abschläge ergeben einen negativen Rest, der keine Forderung ist.
func TestFinalInvoiceBelowAdvances(t *testing.T) {
	c := newFinalCase(t)
	base := c.create(c.request(line(100000, 1900)))
	c.partial(base.ID, 80)
	draft := c.final(base.ID)
	items := []application.ItemRequest{line(60000, 1900)}
	_, err := c.service.Update(c.ctx, draft.ID, c.tenant, application.UpdateInvoiceRequest{Items: &items})
	must(t, err)
	final := c.finalize(draft.ID)
	if final.TotalNet != -20000 || final.TotalVat != -3800 || final.IsOpen() {
		t.Fatalf("negativer Rest: %+v", final)
	}
	if got := c.stats(); got != [3]int64{60000, 11400, 71400} {
		t.Fatalf("Umsatz %v", got)
	}
	_, raw, err := c.service.RenderPDF(c.ctx, final.ID, c.tenant, "")
	if err != nil || len(raw) == 0 {
		t.Fatalf("PDF: %v", err)
	}
}

// Auswertungen je Kunde, Projekt und Gerät sowie DATEV zählen die Leistung genau einmal.
func TestReportsCountFinalInvoiceOnce(t *testing.T) {
	c := newFinalCase(t)
	device, customer := uuid.New(), uuid.New()
	request := c.request(application.ItemRequest{Description: "Pult", Quantity: domain.Whole(3), UnitPrice: 11111, VatRate: rate(1900), EquipmentID: &device}, line(5005, 700))
	request.CustomerID, request.DiscountPct = &customer, 500
	base := c.create(request)
	service := base.TotalNet
	check := func(what string, billed bool, open, net, equipment int64) {
		t.Helper()
		projects, err := c.service.ProjectReport(c.ctx, c.tenant)
		must(t, err)
		if len(projects) != 1 || projects[0].Billed != billed || projects[0].OpenDocuments != open || projects[0].InvoicedNet != net {
			t.Fatalf("%s, Projekt: %+v", what, projects[0])
		}
		customers, err := c.service.CustomerReport(c.ctx, c.tenant, application.Today(), application.Today())
		must(t, err)
		if len(customers) != 1 || customers[0].InvoicedNet != net {
			t.Fatalf("%s, Kunde: %+v", what, customers[0])
		}
		devices, err := c.service.EquipmentReport(c.ctx, c.tenant, application.Today(), application.Today())
		must(t, err)
		if len(devices.Rows) != 1 || devices.Rows[0].InvoicedNet != equipment {
			t.Fatalf("%s, Gerät: %+v statt %d", what, devices.Rows[0], equipment)
		}
	}
	first, second := c.partial(base.ID, 30), c.partial(base.ID, 30)
	shares := first.TotalNet + second.TotalNet
	pult := int64(31666) // 333,33 € abzüglich 5 %
	draft := c.final(base.ID)
	check("nur Abschläge", false, 1, shares, 2*9500)
	final := c.finalize(draft.ID)
	check("mit Schlussrechnung", true, 0, service, pult)

	datev := application.NewDatevService(c.store, zerolog.Nop())
	_, err := datev.UpdateSettings(c.ctx, c.tenant, datevSettings())
	must(t, err)
	file, err := datev.Export(c.ctx, c.tenant, today())
	must(t, err)
	if file.Bookings != 6 || file.Review != 0 || sumBookings(t, file) != base.TotalGross {
		t.Fatalf("DATEV %d Buchungen, Summe %d statt %d:\n%s", file.Bookings, sumBookings(t, file), base.TotalGross, bookings(file))
	}

	_, err = c.service.CreateReversal(c.ctx, final.ID, c.tenant, "Fehler", "")
	must(t, err)
	check("Schlussrechnung storniert", false, 0, shares, 2*9500)
}

// sumBookings zählt Soll minus Haben aller Buchungszeilen in Cent.
func sumBookings(t *testing.T, file *application.DatevFile) (sum int64) {
	t.Helper()
	for _, row := range strings.Split(string(file.Data), "\r\n") {
		cells := strings.SplitN(row, ";", 3)
		if len(cells) < 3 || cells[1] != `"S"` && cells[1] != `"H"` {
			continue
		}
		cents := int64(0)
		for _, char := range cells[0] {
			if char >= '0' && char <= '9' {
				cents = cents*10 + int64(char-'0')
			}
		}
		if cells[1] == `"H"` {
			cents = -cents
		}
		sum += cents
	}
	return sum
}
