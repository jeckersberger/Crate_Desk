package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// testHarness holds the in-memory store and the wired-up router for handler tests.
type testHarness struct {
	router   *chi.Mux
	store    *memoryStore
	company  *fakeCompany
	mailer   *fakeMailer
	details  *fakeDetails
	tenantID uuid.UUID
	adminID  uuid.UUID
}

func newTestHarness() *testHarness { return newHarness(false) }

// newHarness schaltet mit designed die eigene Gestaltung der Belege ein, wie im Betrieb.
func newHarness(designed bool) *testHarness {
	logger := zerolog.Nop()
	store := newMemoryStore()
	company := &fakeCompany{issuer: domain.Issuer{Name: "Testfirma", Street: "Musterweg 1", Zip: "12345", City: "Musterstadt", TaxNumber: "12/345/67890", VatID: "DE000000000"}}
	mailer := &fakeMailer{}
	details := &fakeDetails{}
	design := application.NewDesigner(store, details, logger)
	invoices := application.NewInvoiceService(store, company, mailer, logger)
	quotes := application.NewQuoteService(store, company, mailer, "https://app.example", logger)
	dunning := application.NewDunningService(store, company, mailer, logger)
	if designed {
		invoices.WithDesign(design)
		quotes.WithDesign(design)
		dunning.WithDesign(design)
	}
	healthHandler := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"ok"}`)) }
	noop := func(next http.Handler) http.Handler { return next }
	router := httphandler.NewRouter(
		httphandler.NewInvoiceHandler(invoices, logger),
		httphandler.NewQuoteHandler(quotes, logger),
		httphandler.NewDunningHandler(dunning, logger),
		httphandler.NewBankingHandler(application.NewBankingService(store, logger), logger),
		httphandler.NewDatevHandler(application.NewDatevService(store, logger), logger),
		httphandler.NewPortalHandler(quotes, logger),
		healthHandler, healthHandler, testutil.TestJWTMiddleware(), noop, noop, noop,
		httphandler.NewLayoutHandler(application.NewLayoutService(store, company, design), application.NewDocumentService(store, company, mailer, design, logger), logger),
		httphandler.NewDepositHandler(application.NewDepositService(store, company, design, logger), logger),
	)
	return &testHarness{router: router, store: store, company: company, mailer: mailer, details: details, tenantID: uuid.New(), adminID: uuid.New()}
}

// day liefert das Datum relativ zu heute (Europe/Berlin).
func day(offset int) string {
	today, _ := time.Parse("2006-01-02", application.Today())
	return today.AddDate(0, 0, offset).Format("2006-01-02")
}

// token bildet einen gültig geformten Kundenschlüssel mit 43 Zeichen.
func token(prefix string) string { return (prefix + strings.Repeat("x", 43))[:43] }

// as sendet eine Anfrage als Administrator der Testfirma.
func (h *testHarness) as(method, path string, body any) *httptest.ResponseRecorder {
	req := testutil.NewJSONRequest(method, path, body)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	return h.do(req)
}

// adminToken returns a JWT with admin role.
func (h *testHarness) adminToken() string {
	return testutil.MakeTestToken(h.adminID, h.tenantID, "admin@test.de", "admin")
}

// managerToken returns a JWT with manager role.
func (h *testHarness) managerToken() string {
	return testutil.MakeTestToken(h.adminID, h.tenantID, "manager@test.de", "manager")
}

// viewerToken returns a JWT with viewer role (no write access).
func (h *testHarness) viewerToken() string {
	return testutil.MakeTestToken(uuid.New(), h.tenantID, "viewer@test.de", "viewer")
}

// do executes a request against the test router and returns the recorder.
func (h *testHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// seedInvoice creates a draft invoice in the mock repo and returns it.
func (h *testHarness) seedInvoice(status string) *domain.Invoice {
	number := "RE-2026-00001"
	if status == domain.StatusDraft {
		number = "" // Nummern entstehen erst beim Abschluss
	}
	inv := &domain.Invoice{
		ID:              uuid.New(),
		TenantID:        h.tenantID,
		InvoiceNumber:   number,
		InvoiceType:     domain.InvoiceTypeInvoice,
		Status:          status,
		CustomerName:    "Test Kunde",
		CustomerEmail:   "kunde@test.de",
		CustomerAddress: "Teststraße 1\n12345 Teststadt",
		InvoiceDate:     day(-60),
		DueDate:         day(-30),
		VatRate:         1900,
		TotalNet:        10000,
		TotalVat:        1900,
		TotalGross:      11900,
	}
	h.store.invoices[inv.ID] = *inv
	return inv
}

// seedInvoiceItem creates an item for the given invoice.
func (h *testHarness) seedInvoiceItem(invoiceID uuid.UUID) *domain.InvoiceItem {
	item := &domain.InvoiceItem{
		ID:          uuid.New(),
		TenantID:    h.tenantID,
		InvoiceID:   invoiceID,
		Description: "Testposition",
		Quantity:    domain.Whole(2),
		Unit:        "Stück",
		UnitPrice:   5000,
		VatRate:     1900,
		Position:    1,
	}
	h.store.items[item.ID] = *item
	return item
}

// seedQuote creates a draft quote in the mock repo and returns it.
func (h *testHarness) seedQuote(status string) *domain.Quote {
	q := &domain.Quote{
		ID:               uuid.New(),
		TenantID:         h.tenantID,
		QuoteNumber:      "AN-2026-00001",
		Status:           status,
		CustomerName:     "Test Kunde",
		CustomerEmail:    "kunde@test.de",
		QuoteDate:        day(-3),
		ValidUntil:       day(27),
		VatRate:          1900,
		PaymentTermsDays: 14,
		IntroText:        "Intro",
		OutroText:        "Outro",
	}
	h.store.quotes[q.ID] = *q
	return q
}

// seedQuoteItem ergänzt eine Position über 200 Euro netto.
func (h *testHarness) seedQuoteItem(quoteID uuid.UUID) {
	id := uuid.New()
	h.store.quoteItems[id] = domain.QuoteItem{ID: id, TenantID: h.tenantID, QuoteID: quoteID, Description: "Lautsprecher",
		Quantity: domain.Whole(2), Unit: "Stück", UnitPrice: 10000, VatRate: 1900, Position: 1}
}
