package httphandler

import (
	stderrors "errors"
	"io"
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
)

// BankingHandler handles bank import and auto-matching HTTP endpoints.
type BankingHandler struct {
	service *application.BankingService
	logger  zerolog.Logger
}

// NewBankingHandler creates a new BankingHandler.
func NewBankingHandler(service *application.BankingService, logger zerolog.Logger) *BankingHandler {
	return &BankingHandler{service: service, logger: logger.With().Str("handler", "banking").Logger()}
}

// Import liest einen Kontoauszug (CSV, CAMT, PDF, ZIP) aus dem Anfragekörper (höchstens 10 MB, siehe bodyLimit).
// Mit force=true werden auch Buchungen übernommen, die es an Tag und Betrag gemessen schon gibt.
func (h *BankingHandler) Import(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		raw, err := io.ReadAll(c.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if stderrors.As(err, &tooLarge) {
				return nil, errors.New("BODY_TOO_LARGE", "Die Datei darf höchstens 10 MB groß sein.", http.StatusRequestEntityTooLarge)
			}
			return nil, errors.Wrap(errors.ErrBadRequest, "Die Datei konnte nicht gelesen werden.")
		}
		if len(raw) == 0 {
			return nil, errors.Wrap(errors.ErrBadRequest, "Die Datei ist leer.")
		}
		return h.service.ImportStatement(c.Context(), c.tenantID, raw, r.URL.Query().Get("force") == "true")
	})
}

// AutoMatch schlägt Rechnungen zu offenen Zahlungseingängen vor.
func (h *BankingHandler) AutoMatch(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		matched, err := h.service.AutoMatch(c.Context(), c.tenantID)
		return map[string]int{"matched": matched}, err
	})
}

// ConfirmMatch bucht den Zahlungseingang auf eine Rechnung.
func (h *BankingHandler) ConfirmMatch(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		var req application.ConfirmMatchRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.ConfirmMatch(c.Context(), c.tenantID, req)
	})
}

// ListTransactions returns bank transactions, optionally only matched or unmatched ones.
func (h *BankingHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		var matched *bool
		if value := c.URL.Query().Get("matched"); value == "true" || value == "false" {
			only := value == "true"
			matched = &only
		}
		return h.service.ListTransactions(c.Context(), c.tenantID, matched)
	})
}
