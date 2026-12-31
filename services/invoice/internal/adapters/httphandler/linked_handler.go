package httphandler

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// follow legt aus der Rechnung in der Adresse einen Folgebeleg als Entwurf an.
func (h *InvoiceHandler) follow(w http.ResponseWriter, r *http.Request, create func(context.Context, uuid.UUID, uuid.UUID) (*domain.Invoice, error)) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		created, err := create(c.Context(), id, c.tenantID)
		if err != nil {
			return nil, err
		}
		h.service.RecordAuthor(c.Context(), c.tenantID, created.ID, c.authorization())
		return created, nil
	})
}

// CreateFinalInvoice erstellt die Schlussrechnung zu einem Entwurf mit Abschlägen.
func (h *InvoiceHandler) CreateFinalInvoice(w http.ResponseWriter, r *http.Request) {
	h.follow(w, r, h.service.CreateFinalInvoice)
}

// CreateCreditNote erstellt eine Gutschrift zu einer abgeschlossenen Rechnung.
func (h *InvoiceHandler) CreateCreditNote(w http.ResponseWriter, r *http.Request) {
	h.follow(w, r, h.service.CreateCreditNote)
}

// Advances listet die Abschläge, die bei einem Entwurf noch abzuziehen wären.
func (h *InvoiceHandler) Advances(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.Advances(c.Context(), id, c.tenantID)
	})
}

// Related listet alle verknüpften Belege.
func (h *InvoiceHandler) Related(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.Related(c.Context(), id, c.tenantID)
	})
}
