package httphandler

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/lending"
)

// LoanHandler serves what a company releases for partners, and its loans.
type LoanHandler struct {
	answers
	loans *lending.Service
}

// NewLoanHandler creates a new LoanHandler.
func NewLoanHandler(loans *lending.Service, logger zerolog.Logger) *LoanHandler {
	return &LoanHandler{loans: loans, answers: answers{logger.With().Str("handler", "loan").Logger()}}
}

// Routes: everybody may see loans, but prices, releases and decisions are for
// admins and managers. The switch for the whole company is for admins only.
func (h *LoanHandler) Routes(r chi.Router) {
	manage := middleware.RequireRole("admin", "manager")
	r.Route("/api/v1/federation-lending", func(r chi.Router) {
		r.Use(manage)
		r.Get("/", h.settings)
		r.With(middleware.RequireRole("admin")).Put("/", h.saveSettings)
		r.Get("/shares", h.shares)
		r.Put("/shares", h.saveShare)
		r.Delete("/shares/{id}", h.deleteShare)
		r.Get("/partners/{id}/terms", h.partnerTerms)
		r.Put("/partners/{id}/terms", h.savePartnerTerms)
		r.Post("/partners/{id}/preview", h.preview)
	})
	r.Route("/api/v1/federation-loans", func(r chi.Router) {
		r.Get("/", h.list)
		r.Get("/{id}", h.get)
		r.With(middleware.RequireRole("admin", "manager", "user")).Post("/{id}/brought_back", h.act)
		r.Group(func(r chi.Router) {
			r.Use(manage)
			r.Post("/", h.create)
			r.With(patient).Post("/search", h.search)
			r.Get("/{id}/check", h.check)
			r.With(patient).Post("/{id}/quote", h.quote)
			r.With(patient).Post("/{id}/{action:confirm|propose|decline|cancel|release|crew}", h.decide)
			r.Post("/{id}/{action:agree|refuse|change|withdraw|end}", h.act)
		})
	})
}

// patient gives work that waits for other services more time than the server
// allows by default.
func patient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(lending.ConfirmBudget + 5*time.Second))
		next.ServeHTTP(w, r)
	})
}

func loanCaller(r *http.Request) lending.Caller {
	claims := middleware.GetClaims(r.Context())
	return lending.Caller{TenantID: claims.TenantID, UserID: claims.UserID, Name: claims.Email, Authorization: r.Header.Get("Authorization")}
}

func seesPrices(r *http.Request) bool {
	role := middleware.GetClaims(r.Context()).Role
	return role == "admin" || role == "manager"
}

// body reads the input before work runs with it.
func body[T any](h *LoanHandler, w http.ResponseWriter, r *http.Request, work func(T) (any, error)) {
	var input T
	if err := decodeBody(r, &input); err != nil {
		h.fail(w, r, err)
		return
	}
	data, err := work(input)
	h.done(w, r, data, err)
}

func (h *LoanHandler) settings(w http.ResponseWriter, r *http.Request) {
	settings, err := h.loans.Settings(r.Context(), tenantOf(r))
	h.done(w, r, settings, err)
}

func (h *LoanHandler) saveSettings(w http.ResponseWriter, r *http.Request) {
	body(h, w, r, func(in lending.Settings) (any, error) {
		return h.loans.SaveSettings(r.Context(), tenantOf(r), loanCaller(r).UserID, in)
	})
}

func (h *LoanHandler) shares(w http.ResponseWriter, r *http.Request) {
	shares, err := h.loans.Shares(r.Context(), tenantOf(r))
	h.done(w, r, shares, err)
}

func (h *LoanHandler) saveShare(w http.ResponseWriter, r *http.Request) {
	body(h, w, r, func(in lending.Share) (any, error) { return h.loans.SaveShare(r.Context(), tenantOf(r), in) })
}

func (h *LoanHandler) deleteShare(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(id uuid.UUID) (any, error) {
		return idResult{id}, h.loans.DeleteShare(r.Context(), tenantOf(r), id)
	})
}

func (h *LoanHandler) partnerTerms(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(id uuid.UUID) (any, error) { return h.loans.PartnerTerms(r.Context(), tenantOf(r), id) })
}

// withBody reads the id of the path and the input.
func withBody[T any](h *LoanHandler, w http.ResponseWriter, r *http.Request, work func(uuid.UUID, T) (any, error)) {
	h.withID(w, r, func(id uuid.UUID) (any, error) {
		var input T
		if err := decodeBody(r, &input); err != nil {
			return nil, err
		}
		return work(id, input)
	})
}

func (h *LoanHandler) savePartnerTerms(w http.ResponseWriter, r *http.Request) {
	withBody(h, w, r, func(id uuid.UUID, in lending.PartnerTerms) (any, error) {
		return h.loans.SavePartnerTerms(r.Context(), loanCaller(r), id, in)
	})
}

func (h *LoanHandler) preview(w http.ResponseWriter, r *http.Request) {
	withBody(h, w, r, func(id uuid.UUID, in lending.Query) (any, error) {
		return h.loans.Preview(r.Context(), tenantOf(r), id, in)
	})
}

func (h *LoanHandler) list(w http.ResponseWriter, r *http.Request) {
	p, q := pagination.Parse(r), r.URL.Query()
	filter := lending.Filter{Role: q.Get("role"), Search: q.Get("search"), Page: p.Page, PerPage: p.PerPage}
	if v := q.Get("open"); v != "" {
		open := v == "true"
		filter.Open = &open
	}
	if v := q.Get("project_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			h.fail(w, r, errors.Wrap(errors.ErrBadRequest, "Ungültige project_id"))
			return
		}
		filter.Project = &id
	}
	entries, total, err := h.loans.List(r.Context(), tenantOf(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if !seesPrices(r) {
		for i := range entries {
			entries[i].Total = nil
		}
	}
	response.SuccessWithMeta(w, entries, response.Meta{Page: p.Page, PerPage: p.PerPage, Total: total})
}

// answer hides prices from people who may not see them.
func (h *LoanHandler) answer(r *http.Request, loan *lending.Loan, err error) (any, error) {
	if err == nil && !seesPrices(r) {
		loan.WithoutPrices()
	}
	return loan, err
}

func (h *LoanHandler) get(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(id uuid.UUID) (any, error) {
		loan, err := h.loans.Get(r.Context(), tenantOf(r), id)
		return h.answer(r, loan, err)
	})
}

func (h *LoanHandler) check(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(id uuid.UUID) (any, error) { return h.loans.Check(r.Context(), tenantOf(r), id) })
}

func (h *LoanHandler) create(w http.ResponseWriter, r *http.Request) {
	body(h, w, r, func(in lending.NewLoan) (any, error) { return h.loans.Create(r.Context(), loanCaller(r), in) })
}

func (h *LoanHandler) search(w http.ResponseWriter, r *http.Request) {
	body(h, w, r, func(in struct {
		lending.Query
		Partners []uuid.UUID `json:"partners"`
	}) (any, error) {
		return h.loans.Search(r.Context(), tenantOf(r), in.Query, in.Partners)
	})
}

func (h *LoanHandler) quote(w http.ResponseWriter, r *http.Request) {
	withBody(h, w, r, func(id uuid.UUID, in lending.Terms) (any, error) {
		return h.loans.Quote(r.Context(), tenantOf(r), id, in)
	})
}

// decide handles the actions of the lender.
func (h *LoanHandler) decide(w http.ResponseWriter, r *http.Request) {
	withBody(h, w, r, func(id uuid.UUID, in lending.Input) (any, error) {
		ctx, caller := r.Context(), loanCaller(r)
		switch chi.URLParam(r, "action") {
		case "confirm":
			return h.loans.Confirm(ctx, caller, id, in)
		case "propose":
			return h.loans.Propose(ctx, caller, id, in)
		case "decline":
			return h.loans.Decline(ctx, caller, id, in, false)
		case "cancel":
			return h.loans.Decline(ctx, caller, id, in, true)
		case "crew":
			return h.loans.Staff(ctx, caller, id, in)
		}
		return h.loans.Release(ctx, caller, id, in)
	})
}

// act handles the actions of the borrower.
func (h *LoanHandler) act(w http.ResponseWriter, r *http.Request) {
	withBody(h, w, r, func(id uuid.UUID, in lending.Input) (any, error) {
		action := chi.URLParam(r, "action")
		if action == "end" {
			return h.loans.End(r.Context(), loanCaller(r), id, in)
		}
		if action == "" {
			action = "brought_back"
		}
		loan, err := h.loans.Act(r.Context(), loanCaller(r), id, action, in)
		return h.answer(r, loan, err)
	})
}
