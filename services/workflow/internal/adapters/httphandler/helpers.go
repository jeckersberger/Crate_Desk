package httphandler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/application"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

// parseUUID parses a string into a uuid.UUID, returning an AppError on failure.
func parseUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Ungültige ID.")
	}
	return id, nil
}

// decodeBody reads exactly one JSON object. Unknown fields are rejected so that
// a misspelled or misplaced field is never ignored.
func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.Wrap(errors.ErrBadRequest, "Die übermittelten Daten sind ungültig.")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.Wrap(errors.ErrBadRequest, "Die übermittelten Daten sind ungültig.")
	}
	return nil
}

func callerFrom(r *http.Request, claims *middleware.Claims) application.Caller {
	return application.Caller{
		TenantID:      claims.TenantID,
		Actor:         domain.Actor{ID: claims.UserID, Name: claims.Email, Role: claims.Role},
		Authorization: r.Header.Get("Authorization"),
	}
}
