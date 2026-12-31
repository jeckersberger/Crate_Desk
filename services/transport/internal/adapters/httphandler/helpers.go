package httphandler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// request bundles what every endpoint needs from the authenticated call.
type request struct {
	*http.Request
	tenantID uuid.UUID
	actor    domain.Actor
}

// endpoint returns the response payload or an error.
type endpoint func(r request) (interface{}, error)

// respond authenticates the call, runs the endpoint and writes the envelope.
func respond(w http.ResponseWriter, r *http.Request, status int, run endpoint) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	data, err := run(request{Request: r, tenantID: claims.TenantID, actor: domain.Actor{ID: claims.UserID, Email: claims.Email, Role: claims.Role}})
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	switch {
	case status == http.StatusCreated:
		response.Created(w, data)
	default:
		if page, ok := data.(paged); ok {
			response.SuccessWithMeta(w, page.items, page.meta)
			return
		}
		response.Success(w, data)
	}
}

// paged marks a list payload that carries pagination metadata.
type paged struct {
	items interface{}
	meta  response.Meta
}

// id parses a UUID path parameter.
func (r request) id(param string) (uuid.UUID, error) {
	return parseUUID(chi.URLParam(r.Request, param))
}

// authorization is the caller's credential for lookups at other services.
func (r request) authorization() string { return r.Header.Get("Authorization") }

// decode reads exactly one JSON object. Unknown fields are rejected so that a
// caller never believes in a value the service silently ignored.
func (r request) decode(target interface{}) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body")
	}
	return nil
}

// parseUUID parses a string into a uuid.UUID, returning an AppError on failure.
func parseUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Ungültige UUID: "+raw)
	}
	return id, nil
}
