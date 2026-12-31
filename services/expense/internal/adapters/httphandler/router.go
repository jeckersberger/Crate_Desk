package httphandler

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

func NewRouter(
	categoryHandler *CategoryHandler,
	expenseHandler *ExpenseHandler,
	receiptHandler *ReceiptHandler,
	incomingHandler *IncomingHandler,
	readingHandler *ReadingHandler,
	recurringHandler *RecurringHandler,
	budgetHandler *BudgetHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
) *chi.Mux {
	r := chi.NewRouter()

	r.Use(recoveryMiddleware)
	r.Use(bodyLimit)
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)
		// Ausgaben und Belege gehen nur Administratoren und Manager an.
		r.Use(middleware.RequireRole("admin", "manager"))

		r.Route("/api/v1/expense-categories", func(r chi.Router) {
			r.Get("/", categoryHandler.List)
			r.Get("/{id}", categoryHandler.Get)
			r.Post("/", categoryHandler.Create)
			r.Post("/defaults", categoryHandler.CreateDefaults)
			r.Put("/{id}", categoryHandler.Update)
		})

		r.Route("/api/v1/expenses", func(r chi.Router) {
			r.Get("/", expenseHandler.List)
			r.Get("/summary", expenseHandler.Summary)
			r.Get("/tax-year", expenseHandler.TaxYear)
			r.Get("/{id}", expenseHandler.Get)
			r.Get("/{id}/receipts", receiptHandler.ListReceipts)
			r.Get("/{id}/receipts/{receiptId}", receiptHandler.Download)

			r.Group(func(r chi.Router) {
				r.Post("/", expenseHandler.Create)
				r.Post("/read-receipt", readingHandler.Read)
				r.Put("/{id}", expenseHandler.Update)
				r.Delete("/{id}", expenseHandler.Delete)
				r.Patch("/{id}/approve", expenseHandler.Approve)
				r.Patch("/{id}/reject", expenseHandler.Reject)
				r.Patch("/{id}/reopen", expenseHandler.Reopen)
				r.Patch("/{id}/cancel", expenseHandler.Cancel)
				r.Patch("/{id}/paid", expenseHandler.MarkPaid)
				r.Post("/{id}/receipts", receiptHandler.AddReceipt)
				r.Delete("/{id}/receipts/{receiptId}", receiptHandler.Delete)
			})

			// Eingehende E-Rechnungen
			r.Route("/e-invoices", func(r chi.Router) {
				r.Get("/", incomingHandler.List)
				r.Get("/{incomingId}", incomingHandler.Get)
				r.Get("/{incomingId}/file", incomingHandler.Download)
				r.Post("/", incomingHandler.Upload)
				r.Post("/{incomingId}/adopt", incomingHandler.Adopt)
				r.Delete("/{incomingId}", incomingHandler.Delete)
			})

			r.Route("/recurring", func(r chi.Router) {
				r.Get("/", recurringHandler.List)

				r.Group(func(r chi.Router) {
					r.Post("/", recurringHandler.Create)
					r.Put("/{id}", recurringHandler.Update)
				})

				r.Delete("/{id}", recurringHandler.Delete)
			})

			r.Route("/budgets", func(r chi.Router) {
				r.Get("/", budgetHandler.List)

				r.Group(func(r chi.Router) {
					r.Post("/", budgetHandler.Create)
					r.Put("/{id}", budgetHandler.Update)
				})
			})
		})
	})

	return r
}

// bodyLimit erlaubt 10 MB nur beim Hochladen eines Belegs oder einer E-Rechnung, sonst 1 MB.
func bodyLimit(next http.Handler) http.Handler {
	small, large := middleware.MaxBodySize(1<<20)(next), middleware.MaxBodySize(maxReceiptBody)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSuffix(r.URL.Path, "/")
		upload := path == incomingPath || path == readingPath || strings.HasPrefix(path, "/api/v1/expenses/") && strings.HasSuffix(path, "/receipts")
		if r.Method == http.MethodPost && upload {
			large.ServeHTTP(w, r)
			return
		}
		small.ServeHTTP(w, r)
	})
}
