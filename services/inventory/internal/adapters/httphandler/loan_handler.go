package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// maxLoanBody has room for all rules of a partner or all devices of a loan.
const maxLoanBody = 1 << 20

// LoanHandler serves the federation-service. The gateway does not know these routes.
type LoanHandler struct{ service *application.LoanService }

func NewLoanHandler(service *application.LoanService) *LoanHandler {
	return &LoanHandler{service: service}
}

// Register adds the routes; credential is shared with the other services.
func (h *LoanHandler) Register(r chi.Router, credential string) {
	r.Group(func(r chi.Router) {
		r.Use(servicekey.Require(credential))
		r.Post("/internal/v1/loans/offer", h.Offer)
		r.Get("/internal/v1/loans/lent", h.Lent)
		r.Post("/internal/v1/loans/sync", h.Sync)
	})
}

func (h *LoanHandler) Offer(w http.ResponseWriter, r *http.Request) {
	var req application.LoanOfferRequest
	if err := decodeLimited(r, &req, maxLoanBody); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	offer, err := h.service.Offer(r.Context(), req)
	loanAnswer(w, offer, err)
}

// Lent reports what a project for a partner contains right now.
func (h *LoanHandler) Lent(w http.ResponseWriter, r *http.Request) {
	tenant, err := shopTenant(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	project, err := parseUUID(r.URL.Query().Get("project_id"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	devices, err := h.service.Lent(r.Context(), tenant, project)
	loanAnswer(w, devices, err)
}

// Sync stores the devices a partner lends to this company.
func (h *LoanHandler) Sync(w http.ResponseWriter, r *http.Request) {
	var loan domain.LoanSync
	if err := decodeLimited(r, &loan, maxLoanBody); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	devices, err := h.service.Sync(r.Context(), loan)
	loanAnswer(w, devices, err)
}

func loanAnswer[T any](w http.ResponseWriter, answer T, err error) {
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, answer)
}
