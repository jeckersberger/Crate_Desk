package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

// call ist eine angemeldete Anfrage mit Firma und Benutzer aus dem Token.
type call struct {
	*http.Request
	tenantID, userID uuid.UUID
}

func (c call) id(name string) (uuid.UUID, error) { return parseUUID(chi.URLParam(c.Request, name)) }

func (c call) decode(target any) error {
	err := json.NewDecoder(c.Body).Decode(target)
	var tooLarge *http.MaxBytesError
	switch {
	case err == nil:
		return nil
	case stderrors.As(err, &tooLarge):
		return errors.New("BODY_TOO_LARGE", "Die Anfrage ist zu groß.", http.StatusRequestEntityTooLarge)
	}
	return errors.Wrap(errors.ErrBadRequest, "Die Anfrage enthält ungültige oder zu große Werte.")
}

// optionalID liest eine Kennung aus der Abfrage; leer bedeutet kein Filter.
func (c call) optionalID(name string) (*uuid.UUID, error) {
	raw := c.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	id, err := parseUUID(raw)
	return &id, err
}

func parseUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Ungültige Kennung.")
	}
	return id, nil
}

type listPage struct {
	items any
	meta  response.Meta
}

type empty struct{}

// serve prüft die Anmeldung, ruft fn auf und schreibt Ergebnis oder Fehler.
func serve(w http.ResponseWriter, r *http.Request, logger zerolog.Logger, status int, fn func(call) (any, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	result, err := fn(call{r, claims.TenantID, claims.UserID})
	if err != nil {
		var appErr *errors.AppError
		if !stderrors.As(err, &appErr) {
			logger.Error().Err(err).Str("method", r.Method).Msg("request failed")
		}
		errors.HandleError(w, err)
		return
	}
	switch value := result.(type) {
	case listPage:
		response.SuccessWithMeta(w, value.items, value.meta)
	case file:
		value.write(w)
	case empty:
		response.NoContent(w)
	default:
		if status == http.StatusCreated {
			response.Created(w, result)
		} else {
			response.Success(w, result)
		}
	}
}
