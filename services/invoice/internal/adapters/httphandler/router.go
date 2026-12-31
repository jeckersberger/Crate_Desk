package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

// bodyLimit erlaubt 10 MB nur für den Bankimport, sonst 1 MB.
func bodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(1 << 20)
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/banking/import" {
			limit = 10 << 20
		}
		middleware.MaxBodySize(limit)(next).ServeHTTP(w, r)
	})
}

// NewRouter verbindet alle Endpunkte des Rechnungsdienstes.
func NewRouter(
	invoiceHandler *InvoiceHandler,
	quoteHandler *QuoteHandler,
	dunningHandler *DunningHandler,
	bankingHandler *BankingHandler,
	datevHandler *DatevHandler,
	portalHandler *PortalHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
	layoutHandler *LayoutHandler,
	depositHandler *DepositHandler,
) *chi.Mux {
	r := chi.NewRouter()

	r.Use(recoveryMiddleware)
	r.Use(bodyLimit)
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	// Public customer portal (no JWT required, token-based access)
	r.Route("/api/v1/public/quotes", func(r chi.Router) {
		r.Get("/{token}", portalHandler.GetPublicQuote)
		r.Get("/{token}/pdf", portalHandler.GetPublicPDF)
		r.Post("/{token}/respond", portalHandler.RespondToQuote)
	})

	if layoutHandler != nil {
		r.With(jwtMiddleware).Route("/api/v1/invoices/documents", layoutHandler.RegisterDocuments)
	}

	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)
		// Rechnungen, Angebote, Mahnungen und Bank gehen nur Administratoren und Manager an.
		r.Use(middleware.RequireRole("admin", "manager"))

		r.Route("/api/v1/invoices", func(r chi.Router) {
			if layoutHandler != nil {
				layoutHandler.Register(r)
			}
			if depositHandler != nil {
				depositHandler.Register(r)
			}
			r.Get("/", invoiceHandler.List)
			r.Get("/search", invoiceHandler.Search)
			r.Get("/stats", invoiceHandler.Stats)
			r.Get("/payments", invoiceHandler.PaymentsByPeriod)
			r.Route("/report", invoiceHandler.reportRoutes)
			r.Get("/{id}", invoiceHandler.Get)
			r.Get("/{id}/items", invoiceHandler.ListItems)
			r.Get("/{id}/payments", invoiceHandler.ListPayments)
			r.Get("/{id}/advances", invoiceHandler.Advances)
			r.Get("/{id}/related", invoiceHandler.Related)
			r.Get("/{id}/pdf", invoiceHandler.GeneratePDF)
			r.Get("/{id}/e-invoice", invoiceHandler.DownloadEInvoice)

			r.Group(func(r chi.Router) {
				// Der Export vergibt fehlende Debitorennummern und schreibt damit.
				r.Get("/datev-export", datevHandler.Export)
				r.Get("/datev/settings", datevHandler.GetSettings)
				r.Put("/datev/settings", datevHandler.UpdateSettings)
				r.Get("/datev/debtors", datevHandler.ListDebtors)
				r.Put("/datev/debtors/{customerId}", datevHandler.UpdateDebtor)
				r.Post("/", invoiceHandler.Create)
				r.Put("/{id}", invoiceHandler.Update)
				r.Get("/{id}/e-invoice/check", invoiceHandler.CheckEInvoice)
				r.Patch("/{id}/finalize", invoiceHandler.Finalize)
				r.Post("/{id}/finalize", invoiceHandler.Finalize)
				r.Post("/{id}/items", invoiceHandler.AddItem)
				r.Delete("/{id}/items/{itemId}", invoiceHandler.RemoveItem)
				r.Post("/{id}/payments", invoiceHandler.AddPayment)
				r.Post("/{id}/payments/{paymentId}/reverse", invoiceHandler.ReversePayment)
				r.Post("/{id}/reversal", invoiceHandler.CreateReversal)
				r.Post("/{id}/send", invoiceHandler.SendEmail)
				r.Post("/{id}/mark-sent", invoiceHandler.MarkSent)
				r.Post("/{id}/partial", invoiceHandler.CreatePartialInvoice)
				r.Post("/{id}/final", invoiceHandler.CreateFinalInvoice)
				r.Post("/{id}/credit-note", invoiceHandler.CreateCreditNote)
			})

			// Delete: admin only
			r.With(middleware.RequireRole("admin")).Delete("/{id}", invoiceHandler.Delete)
		})

		r.Route("/api/v1/quotes", func(r chi.Router) {
			r.Get("/", quoteHandler.List)
			r.Get("/{id}", quoteHandler.Get)
			r.Get("/{id}/items", quoteHandler.ListItems)
			r.Get("/{id}/pdf", quoteHandler.GeneratePDF)
			r.Group(func(r chi.Router) {
				r.Post("/", quoteHandler.Create)
				r.Put("/{id}", quoteHandler.Update)
				r.Delete("/{id}", quoteHandler.Delete)
				r.Post("/{id}/items", quoteHandler.AddItem)
				r.Delete("/{id}/items/{itemId}", quoteHandler.RemoveItem)
				r.Post("/{id}/convert-to-invoice", quoteHandler.ConvertToInvoice)
				r.Patch("/{id}/status", quoteHandler.UpdateStatus)
				r.Patch("/{id}/project", quoteHandler.LinkProject)
				r.Post("/{id}/share", quoteHandler.Share)
				r.Delete("/{id}/share", quoteHandler.RevokeShare)
				r.Post("/{id}/send", quoteHandler.SendEmail)
			})
		})

		// Dunning (Mahnwesen) endpoints. In /entries/{id} ist id beim Lesen der
		// Liste die Rechnung, bei den Aktionen die Mahnung.
		r.Route("/api/v1/dunning", func(r chi.Router) {
			r.Get("/overdue", dunningHandler.ListOverdue)
			r.Get("/pending", dunningHandler.ListPending)
			r.Get("/entries/{id}", dunningHandler.ListEntries)
			r.Get("/entries/{id}/pdf", dunningHandler.GeneratePDF)
			r.Get("/config", dunningHandler.GetConfig)
			r.Group(func(r chi.Router) {
				r.Post("/send-reminder", dunningHandler.SendReminder)
				r.Post("/entries/{id}/send", dunningHandler.SendEntry)
				r.Post("/entries/{id}/cancel", dunningHandler.CancelEntry)
				r.Put("/config", dunningHandler.UpdateConfig)
				r.Post("/check", dunningHandler.RunCheck)
			})
		})

		// Banking (Bank-Import & Auto-Matching) endpoints.
		r.Route("/api/v1/banking", func(r chi.Router) {
			r.Get("/transactions", bankingHandler.ListTransactions)
			r.Group(func(r chi.Router) {
				r.Post("/import", bankingHandler.Import)
				r.Post("/auto-match", bankingHandler.AutoMatch)
				r.Post("/confirm-match", bankingHandler.ConfirmMatch)
			})
		})

		// DATEV Export endpoint.
		r.Route("/api/v1/export", func(r chi.Router) {
			r.Get("/datev", datevHandler.Export)
		})
	})

	return r
}
