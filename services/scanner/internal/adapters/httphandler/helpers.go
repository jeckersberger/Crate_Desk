package httphandler

import (
	"github.com/google/uuid"
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func applyOperationHeader(r *http.Request, operationID *string) error {
	raw := r.Header.Get("Idempotency-Key")
	if raw == "" {
		return nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return errors.Wrap(errors.ErrBadRequest, "Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if *operationID != "" {
		bodyID, err := uuid.Parse(*operationID)
		if err != nil || bodyID != id {
			return errors.Wrap(errors.ErrBadRequest, "Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
		}
	}
	*operationID = id.String()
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
