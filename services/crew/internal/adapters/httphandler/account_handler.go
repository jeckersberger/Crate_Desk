package httphandler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
)

// AccountHandler verknüpft Crew-Mitglieder mit Benutzerkonten (nur Administratoren).
type AccountHandler struct {
	service *application.AccountService
}

func NewAccountHandler(service *application.AccountService) *AccountHandler {
	return &AccountHandler{service: service}
}

var errAccountBody = errors.Wrap(errors.ErrBadRequest, "Bitte ein Benutzerkonto angeben oder die Verknüpfung mit null lösen.")

// accountInput liest user_id. Das Feld ist Pflicht, damit ein leerer Body nichts löst.
func accountInput(r *http.Request) (*uuid.UUID, error) {
	var body struct {
		UserID json.RawMessage `json:"user_id"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || len(body.UserID) == 0 {
		return nil, errAccountBody
	}
	var id *uuid.UUID
	if err := json.Unmarshal(body.UserID, &id); err != nil || id != nil && *id == uuid.Nil {
		return nil, errAccountBody
	}
	return id, nil
}

// Set handles PUT /api/v1/crew/{id}/account.
func (h *AccountHandler) Set(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, func(claims *middleware.Claims, memberID uuid.UUID) (any, error) {
		userID, err := accountInput(r)
		if err != nil {
			return nil, err
		}
		actor := actorOf(claims)
		return h.service.Set(r.Context(), claims.TenantID, memberID, userID, actor, r.Header.Get("Authorization"))
	})
}

// History handles GET /api/v1/crew/{id}/account-events.
func (h *AccountHandler) History(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, func(claims *middleware.Claims, memberID uuid.UUID) (any, error) {
		return h.service.History(r.Context(), claims.TenantID, memberID)
	})
}

func (h *AccountHandler) handle(w http.ResponseWriter, r *http.Request, run func(*middleware.Claims, uuid.UUID) (any, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	memberID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	result, err := run(claims, memberID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
