package httphandler

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

type ExpenseHandler struct {
	service *application.ExpenseService
	logger  zerolog.Logger
}

func NewExpenseHandler(service *application.ExpenseService, logger zerolog.Logger) *ExpenseHandler {
	return &ExpenseHandler{service, logger.With().Str("handler", "expense").Logger()}
}

func (h *ExpenseHandler) Create(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		var input application.ExpenseInput
		if err := c.decode(&input); err != nil {
			return nil, err
		}
		return h.service.Create(c.Context(), c.tenantID, c.userID, input)
	})
}

func expenseFilter(c call) (domain.ExpenseFilter, error) {
	query := c.URL.Query()
	filter := domain.ExpenseFilter{Status: query.Get("status"), Query: query.Get("q"), From: query.Get("from"), To: query.Get("to"), Review: query.Get("review") == "true"}
	var err error
	if filter.ProjectID, err = c.optionalID("project_id"); err != nil {
		return filter, err
	}
	filter.CategoryID, err = c.optionalID("category_id")
	return filter, err
}

func (h *ExpenseHandler) List(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		filter, err := expenseFilter(c)
		if err != nil {
			return nil, err
		}
		page := pagination.Parse(r)
		filter.Page, filter.PerPage = page.Page, page.PerPage
		items, total, err := h.service.List(c.Context(), c.tenantID, filter)
		return listPage{items, response.Meta{Page: page.Page, PerPage: page.PerPage, Total: total}}, err
	})
}

func (h *ExpenseHandler) Summary(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		filter, err := expenseFilter(c)
		if err != nil {
			return nil, err
		}
		return h.service.Summary(c.Context(), c.tenantID, filter)
	})
}

// TaxYear liefert die Belege eines Jahres nach Zahltag.
func (h *ExpenseHandler) TaxYear(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		year, err := strconv.Atoi(c.URL.Query().Get("year"))
		if err != nil {
			return nil, domain.Invalid("Bitte ein gültiges Jahr angeben.")
		}
		return h.service.TaxYear(c.Context(), c.tenantID, year)
	})
}

func (h *ExpenseHandler) Get(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		return h.service.GetByID(c.Context(), id, c.tenantID)
	})
}

func (h *ExpenseHandler) Update(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		var input application.ExpenseInput
		if err := c.decode(&input); err != nil {
			return nil, err
		}
		return h.service.Update(c.Context(), id, c.tenantID, input)
	})
}

func (h *ExpenseHandler) Approve(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		return h.service.Approve(c.Context(), id, c.tenantID, c.userID)
	})
}

func (h *ExpenseHandler) Reject(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.decode(&body); err != nil {
			return nil, err
		}
		return h.service.Reject(c.Context(), id, c.tenantID, body.Reason)
	})
}

func (h *ExpenseHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.decode(&body); err != nil {
			return nil, err
		}
		return h.service.Cancel(c.Context(), id, c.tenantID, c.userID, body.Reason)
	})
}

// MarkPaid trägt den Zahltag eines freigegebenen Belegs ein.
func (h *ExpenseHandler) MarkPaid(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		var body struct {
			PaidDate string `json:"paid_date"`
		}
		if err := c.decode(&body); err != nil {
			return nil, err
		}
		return h.service.MarkPaid(c.Context(), id, c.tenantID, body.PaidDate)
	})
}

func (h *ExpenseHandler) Reopen(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		return h.service.Reopen(c.Context(), id, c.tenantID)
	})
}

func (h *ExpenseHandler) Delete(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(c call, id uuid.UUID) (any, error) {
		return empty{}, h.service.Delete(c.Context(), id, c.tenantID)
	})
}

func (h *ExpenseHandler) withID(w http.ResponseWriter, r *http.Request, fn func(call, uuid.UUID) (any, error)) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return fn(c, id)
	})
}
