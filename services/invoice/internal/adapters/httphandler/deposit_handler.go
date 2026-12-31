package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// DepositHandler bedient die Kautionen unter /api/v1/invoices/deposits.
type DepositHandler struct {
	service *application.DepositService
	logger  zerolog.Logger
}

// NewDepositHandler erzeugt den Handler.
func NewDepositHandler(service *application.DepositService, logger zerolog.Logger) *DepositHandler {
	return &DepositHandler{service: service, logger: logger.With().Str("handler", "deposit").Logger()}
}

// Register ergänzt die Endpunkte; die Rolle prüft der Router.
func (h *DepositHandler) Register(r chi.Router) {
	r.Route("/deposits", func(r chi.Router) {
		r.Get("/", h.handle(http.StatusOK, h.list))
		r.Post("/", h.handle(http.StatusCreated, h.create))
		r.Get("/summary", h.handle(http.StatusOK, func(c call) (any, error) { return h.service.Summary(c.Context(), c.tenantID) }))
		r.Get("/retained", h.handle(http.StatusOK, func(c call) (any, error) {
			return h.service.Retained(c.Context(), c.tenantID, c.URL.Query().Get("from"), c.URL.Query().Get("to"))
		}))
		r.Put("/{id}", h.one(http.StatusOK, h.update))
		r.Delete("/{id}", h.one(http.StatusNoContent, func(c call, id uuid.UUID) (any, error) { return empty{}, h.service.Delete(c.Context(), id, c.tenantID) }))
		r.Post("/{id}/movements", h.one(http.StatusCreated, h.move))
		r.Post("/{id}/movements/{movementId}/reverse", h.one(http.StatusCreated, h.reverse))
		r.Get("/{id}/movements/{movementId}/receipt", h.one(http.StatusOK, h.receipt))
	})
}

func (h *DepositHandler) handle(status int, fn func(call) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { serve(w, r, h.logger, status, fn) }
}

func (h *DepositHandler) one(status int, fn func(call, uuid.UUID) (any, error)) http.HandlerFunc {
	return h.handle(status, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return fn(c, id)
	})
}

func (h *DepositHandler) list(c call) (any, error) {
	params := pagination.Parse(c.Request)
	projectID, err := c.optionalUUID("project_id")
	if err != nil {
		return nil, err
	}
	customerID, err := c.optionalUUID("customer_id")
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.List(c.Context(), c.tenantID, domain.DepositFilter{Page: params.Page, PerPage: params.PerPage,
		State: c.URL.Query().Get("state"), Query: c.URL.Query().Get("q"), ProjectID: projectID, CustomerID: customerID})
	return page{items, params, total}, err
}

func (h *DepositHandler) create(c call) (any, error) {
	var req application.CreateDepositRequest
	if err := c.decode(&req); err != nil {
		return nil, err
	}
	return h.service.Create(c.Context(), c.tenantID, c.userID(), req, c.authorization())
}

func (h *DepositHandler) update(c call, id uuid.UUID) (any, error) {
	var req application.UpdateDepositRequest
	if err := c.decode(&req); err != nil {
		return nil, err
	}
	return h.service.Update(c.Context(), id, c.tenantID, req)
}

func (h *DepositHandler) move(c call, id uuid.UUID) (any, error) {
	var req application.DepositMovementRequest
	if err := c.decode(&req); err != nil {
		return nil, err
	}
	return h.service.Move(c.Context(), id, c.tenantID, c.userID(), req)
}

func (h *DepositHandler) reverse(c call, id uuid.UUID) (any, error) {
	movementID, err := c.id("movementId")
	if err != nil {
		return nil, err
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := c.decode(&req); err != nil {
		return nil, err
	}
	return h.service.Reverse(c.Context(), id, movementID, c.tenantID, c.userID(), req.Reason)
}

func (h *DepositHandler) receipt(c call, id uuid.UUID) (any, error) {
	movementID, err := c.id("movementId")
	if err != nil {
		return nil, err
	}
	receipt, err := h.service.Receipt(c.Context(), id, movementID, c.tenantID, c.authorization())
	if err != nil {
		return nil, err
	}
	return pdfFile{receipt.Number, receipt.PDF}, nil
}
