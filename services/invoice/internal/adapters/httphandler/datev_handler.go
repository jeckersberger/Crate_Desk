package httphandler

import (
	"net/http"
	"strconv"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
)

// DatevHandler handles DATEV export HTTP endpoints.
type DatevHandler struct {
	service *application.DatevService
	logger  zerolog.Logger
}

// NewDatevHandler creates a new DatevHandler.
func NewDatevHandler(service *application.DatevService, logger zerolog.Logger) *DatevHandler {
	return &DatevHandler{service: service, logger: logger.With().Str("handler", "datev").Logger()}
}

// GetSettings liefert Berater-, Mandantennummer und Kontenangaben.
func (h *DatevHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.GetSettings(c.Context(), c.tenantID)
	})
}

// UpdateSettings speichert die DATEV-Angaben der Firma.
func (h *DatevHandler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		var req application.UpdateDatevSettingsRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.UpdateSettings(c.Context(), c.tenantID, req)
	})
}

// ListDebtors liefert die Kunden mit ihren Debitorennummern.
func (h *DatevHandler) ListDebtors(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.ListDebtors(c.Context(), c.tenantID)
	})
}

// UpdateDebtor ändert die Debitorennummer eines Kunden.
func (h *DatevHandler) UpdateDebtor(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		customerID, err := c.id("customerId")
		if err != nil {
			return nil, err
		}
		var req struct {
			AccountNumber int64 `json:"account_number"`
		}
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.UpdateDebtor(c.Context(), c.tenantID, customerID, req.AccountNumber)
	})
}

// Export liefert den Buchungsstapel als Datei. X-Datev-Review nennt die Zahl
// der Buchungen, die ohne eindeutiges Erlöskonto geprüft werden müssen.
func (h *DatevHandler) Export(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		query := c.URL.Query()
		file, err := h.service.Export(c.Context(), c.tenantID, application.DatevExportRequest{FromDate: query.Get("from"), ToDate: query.Get("to")})
		if err != nil {
			return nil, err
		}
		return datevFile{file}, nil
	})
}

type datevFile struct{ *application.DatevFile }

func writeDatev(w http.ResponseWriter, file datevFile) {
	// Der Name besteht nur aus festen Teilen und geprüften Datumsangaben.
	w.Header().Set("Content-Type", "text/csv; charset=windows-1252")
	w.Header().Set("Content-Disposition", `attachment; filename="`+file.Name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Datev-Review", strconv.Itoa(file.Review))
	_, _ = w.Write(file.Data)
}
