package httphandler

import (
	stderrors "errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

// ConnectionHandler lets signed-in users manage connections to partners. The
// endpoints for the partners' servers are peer.Link.Routes.
type ConnectionHandler struct {
	answers
	link *peer.Link
}

// answers are what the handlers of this package have in common.
type answers struct{ logger zerolog.Logger }

// NewConnectionHandler creates a new ConnectionHandler.
func NewConnectionHandler(link *peer.Link, logger zerolog.Logger) *ConnectionHandler {
	return &ConnectionHandler{link: link, answers: answers{logger.With().Str("handler", "connection").Logger()}}
}

// Routes: admins and managers may look and test, only admins may change.
func (h *ConnectionHandler) Routes(r chi.Router) {
	r.Route("/api/v1/federation-connections", func(r chi.Router) {
		r.Use(middleware.RequireRole("admin", "manager"))
		r.Get("/", h.List)
		r.Get("/profile", h.Profile)
		r.Get("/invitations", h.Invitations)
		r.Post("/{id}/test", h.Test)

		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireRole("admin"))
			r.Put("/profile", h.SaveProfile)
			r.Post("/profile/reset", h.ResetProfile)
			r.Post("/invitations", h.Invite)
			r.Post("/invitations/{id}/revoke", h.Revoke)
			r.Post("/preview", h.Preview)
			r.Post("/connect", h.Connect)
			r.Post("/{id}/disconnect", h.Disconnect)
		})
	})
}

type idResult struct {
	ID uuid.UUID `json:"id"`
}

// fail answers with the error; technical ones are logged and not shown.
func (h answers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var known *errors.AppError
	if !stderrors.As(err, &known) {
		h.logger.Error().Err(err).Str("path", r.URL.Path).Msg("request failed")
		err = errors.ErrInternal
	}
	errors.HandleError(w, err)
}

func (h answers) done(w http.ResponseWriter, r *http.Request, data any, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.Success(w, data)
}

func tenantOf(r *http.Request) uuid.UUID { return middleware.GetClaims(r.Context()).TenantID }

// List handles GET /api/v1/federation-connections.
func (h *ConnectionHandler) List(w http.ResponseWriter, r *http.Request) {
	p := pagination.Parse(r)
	items, total, err := h.link.Connections(r.Context(), tenantOf(r), p.PerPage, (p.Page-1)*p.PerPage)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: p.Page, PerPage: p.PerPage, Total: total})
}

// Invitations handles GET /api/v1/federation-connections/invitations.
func (h *ConnectionHandler) Invitations(w http.ResponseWriter, r *http.Request) {
	p := pagination.Parse(r)
	items, total, err := h.link.Invitations(r.Context(), tenantOf(r), p.PerPage, (p.Page-1)*p.PerPage)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: p.Page, PerPage: p.PerPage, Total: total})
}

// Profile handles GET /api/v1/federation-connections/profile.
func (h *ConnectionHandler) Profile(w http.ResponseWriter, r *http.Request) {
	profile, err := h.link.Profile(r.Context(), tenantOf(r))
	h.done(w, r, profile, err)
}

// SaveProfile handles PUT /api/v1/federation-connections/profile.
func (h *ConnectionHandler) SaveProfile(w http.ResponseWriter, r *http.Request) {
	var input peer.ProfileInput
	if err := decodeBody(r, &input); err != nil {
		h.fail(w, r, err)
		return
	}
	profile, err := h.link.SaveProfile(r.Context(), tenantOf(r), input)
	h.done(w, r, profile, err)
}

// ResetProfile handles POST /api/v1/federation-connections/profile/reset.
func (h *ConnectionHandler) ResetProfile(w http.ResponseWriter, r *http.Request) {
	profile, err := h.link.ResetIdentity(r.Context(), tenantOf(r))
	h.done(w, r, profile, err)
}

// Invite handles POST /api/v1/federation-connections/invitations. The answer
// contains the code, which is never shown again.
func (h *ConnectionHandler) Invite(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PartnerID *uuid.UUID `json:"partner_id"`
	}
	if err := decodeBody(r, &input); err != nil {
		h.fail(w, r, err)
		return
	}
	created, err := h.link.Invite(r.Context(), tenantOf(r), middleware.GetClaims(r.Context()).UserID, input.PartnerID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.Created(w, created)
}

// Revoke handles POST /api/v1/federation-connections/invitations/{id}/revoke.
func (h *ConnectionHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(id uuid.UUID) (any, error) { return idResult{id}, h.link.Revoke(r.Context(), tenantOf(r), id) })
}

// Preview handles POST /api/v1/federation-connections/preview.
func (h *ConnectionHandler) Preview(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Code string `json:"code"`
	}
	if err := decodeBody(r, &input); err != nil {
		h.fail(w, r, err)
		return
	}
	preview, err := h.link.Preview(r.Context(), tenantOf(r), input.Code)
	h.done(w, r, preview, err)
}

// Connect handles POST /api/v1/federation-connections/connect.
func (h *ConnectionHandler) Connect(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Code      string     `json:"code"`
		PartnerID *uuid.UUID `json:"partner_id"`
	}
	if err := decodeBody(r, &input); err != nil {
		h.fail(w, r, err)
		return
	}
	id, err := h.link.Connect(r.Context(), tenantOf(r), input.Code, input.PartnerID)
	h.done(w, r, idResult{id}, err)
}

// Test handles POST /api/v1/federation-connections/{id}/test.
func (h *ConnectionHandler) Test(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(id uuid.UUID) (any, error) { return h.link.Check(r.Context(), tenantOf(r), id) })
}

// Disconnect handles POST /api/v1/federation-connections/{id}/disconnect.
func (h *ConnectionHandler) Disconnect(w http.ResponseWriter, r *http.Request) {
	h.withID(w, r, func(id uuid.UUID) (any, error) { return idResult{id}, h.link.Disconnect(r.Context(), tenantOf(r), id) })
}

func (h answers) withID(w http.ResponseWriter, r *http.Request, work func(uuid.UUID) (any, error)) {
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	data, err := work(id)
	h.done(w, r, data, err)
}
