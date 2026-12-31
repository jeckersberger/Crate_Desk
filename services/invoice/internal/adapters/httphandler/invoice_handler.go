package httphandler

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// InvoiceHandler handles invoice HTTP endpoints.
type InvoiceHandler struct {
	service *application.InvoiceService
	logger  zerolog.Logger
}

// NewInvoiceHandler creates a new InvoiceHandler.
func NewInvoiceHandler(service *application.InvoiceService, logger zerolog.Logger) *InvoiceHandler {
	return &InvoiceHandler{service: service, logger: logger.With().Str("handler", "invoice").Logger()}
}

func (h *InvoiceHandler) list(c call) (any, error) {
	params, query := pagination.Parse(c.Request), c.URL.Query()
	projectID, err := c.optionalUUID("project_id")
	if err != nil {
		return nil, err
	}
	customerID, err := c.optionalUUID("customer_id")
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.List(c.Context(), c.tenantID, domain.InvoiceFilter{
		Page: params.Page, PerPage: params.PerPage, Status: query.Get("status"), ProjectID: projectID, CustomerID: customerID,
		Query: query.Get("q"), From: query.Get("from"), To: query.Get("to"),
	})
	return page{items, params, total}, err
}

// List liefert Rechnungen, gefiltert nach status, project_id, customer_id, q, from und to.
func (h *InvoiceHandler) List(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, h.list)
}

// Search ist die Liste mit Pflicht-Suchbegriff.
func (h *InvoiceHandler) Search(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		if c.URL.Query().Get("q") == "" {
			return nil, errors.Wrap(errors.ErrBadRequest, "Suchbegriff (q) ist erforderlich")
		}
		return h.list(c)
	})
}

// Stats liefert Summen für einen Zeitraum, wahlweise für ein Projekt.
func (h *InvoiceHandler) Stats(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		projectID, err := c.optionalUUID("project_id")
		if err != nil {
			return nil, err
		}
		query := c.URL.Query()
		return h.service.Stats(c.Context(), c.tenantID, domain.StatsFilter{From: query.Get("from"), To: query.Get("to"), ProjectID: projectID})
	})
}

// PaymentsByPeriod liefert alle Zahlungen eines Zeitraums für die Jahresübersicht.
func (h *InvoiceHandler) PaymentsByPeriod(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		query := c.URL.Query()
		return h.service.PaymentsByPeriod(c.Context(), c.tenantID, query.Get("from"), query.Get("to"))
	})
}

// Get returns a single invoice.
func (h *InvoiceHandler) Get(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.GetByID(c.Context(), id, c.tenantID)
	})
}

// Create legt einen Entwurf an.
func (h *InvoiceHandler) Create(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		var req application.CreateInvoiceRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		created, err := h.service.Create(c.Context(), c.tenantID, req)
		if err != nil {
			return nil, err
		}
		h.service.RecordAuthor(c.Context(), c.tenantID, created.ID, c.authorization())
		return created, nil
	})
}

// Update ändert einen Entwurf.
func (h *InvoiceHandler) Update(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.UpdateInvoiceRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.Update(c.Context(), id, c.tenantID, req)
	})
}

// Delete löscht einen Entwurf.
func (h *InvoiceHandler) Delete(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return map[string]string{"message": "Rechnungsentwurf gelöscht"}, h.service.Delete(c.Context(), id, c.tenantID)
	})
}

// Finalize schließt einen Entwurf unveränderlich ab.
func (h *InvoiceHandler) Finalize(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.FinalizeRequest
		if c.ContentLength != 0 {
			if err := c.decode(&req); err != nil {
				return nil, err
			}
		}
		return h.service.FinalizeWith(c.Context(), id, c.tenantID, req, c.authorization())
	})
}

// CreateReversal erstellt die Stornorechnung.
func (h *InvoiceHandler) CreateReversal(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req struct {
			Reason string `json:"reason"`
		}
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.CreateReversal(c.Context(), id, c.tenantID, req.Reason, c.authorization())
	})
}

// CreatePartialInvoice erstellt eine Teilrechnung aus einem Entwurf.
func (h *InvoiceHandler) CreatePartialInvoice(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.CreatePartialInvoiceRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		created, err := h.service.CreatePartialInvoice(c.Context(), id, c.tenantID, req.Percentage)
		if err != nil {
			return nil, err
		}
		h.service.RecordAuthor(c.Context(), c.tenantID, created.ID, c.authorization())
		return created, nil
	})
}

// ListItems returns all items of an invoice.
func (h *InvoiceHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.ListItems(c.Context(), id, c.tenantID)
	})
}

// AddItem ergänzt eine Position im Entwurf.
func (h *InvoiceHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.ItemRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.AddItem(c.Context(), id, c.tenantID, req)
	})
}

// RemoveItem entfernt eine Position aus dem Entwurf.
func (h *InvoiceHandler) RemoveItem(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		itemID, err := c.id("itemId")
		if err != nil {
			return nil, err
		}
		return empty{}, h.service.RemoveItem(c.Context(), id, itemID, c.tenantID)
	})
}

// ListPayments returns all payments of an invoice.
func (h *InvoiceHandler) ListPayments(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.ListPayments(c.Context(), id, c.tenantID)
	})
}

// AddPayment bucht einen Zahlungseingang.
func (h *InvoiceHandler) AddPayment(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.AddPaymentRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.AddPayment(c.Context(), id, c.tenantID, req)
	})
}

// ReversePayment bucht eine Zahlung durch eine Gegenbuchung aus.
func (h *InvoiceHandler) ReversePayment(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		paymentID, err := c.id("paymentId")
		if err != nil {
			return nil, err
		}
		var req struct {
			Reason     string `json:"reason"`
			RefundDate string `json:"refund_date"`
		}
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.ReversePayment(c.Context(), id, paymentID, c.tenantID, req.Reason, req.RefundDate)
	})
}

// GeneratePDF liefert die Rechnung als PDF.
func (h *InvoiceHandler) GeneratePDF(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		inv, raw, err := h.service.RenderPDF(c.Context(), id, c.tenantID, c.authorization())
		if err != nil {
			return nil, err
		}
		name := inv.InvoiceNumber
		if name == "" {
			name = "Rechnungsentwurf"
		}
		return pdfFile{name, raw}, nil
	})
}

// SendEmail verschickt die Rechnung an die E-Mail-Adresse des Kunden.
func (h *InvoiceHandler) SendEmail(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.SendEmail(c.Context(), id, c.tenantID, c.authorization())
	})
}

// MarkSent merkt den Versand auf anderem Weg vor.
func (h *InvoiceHandler) MarkSent(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.MarkSent(c.Context(), id, c.tenantID)
	})
}

// CheckEInvoice nennt zu einem Entwurf, welche Angaben der E-Rechnung fehlen.
func (h *InvoiceHandler) CheckEInvoice(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.CheckEInvoice(c.Context(), id, c.tenantID, c.authorization())
	})
}

// DownloadEInvoice liefert das beim Abschluss gespeicherte XML.
func (h *InvoiceHandler) DownloadEInvoice(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		number, raw, err := h.service.EInvoiceXML(c.Context(), id, c.tenantID)
		return xmlFile{number, raw}, err
	})
}
