package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
)

func parseUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Ungültige Kennung")
	}
	return id, nil
}

// queryID liest einen optionalen UUID-Filter aus der Adresse.
func queryID(r *http.Request, name string) (*uuid.UUID, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, errors.Wrap(errors.ErrBadRequest, "Ungültiger Filter "+name)
	}
	return &id, nil
}

func decode(r *http.Request, target any) error {
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		return errors.Wrap(errors.ErrBadRequest, "Ungültige Anfragedaten")
	}
	return nil
}

// decodeOptional akzeptiert auch eine Anfrage ohne Inhalt.
func decodeOptional(r *http.Request, target any) error {
	err := json.NewDecoder(r.Body).Decode(target)
	if err != nil && !stderrors.Is(err, io.EOF) {
		return errors.Wrap(errors.ErrBadRequest, "Ungültige Anfragedaten")
	}
	return nil
}

// actor reicht das Token für Aufrufe anderer Dienste weiter.
func actor(r *http.Request, claims *middleware.Claims) application.Actor {
	return application.Actor{TenantID: claims.TenantID, UserID: claims.UserID, Authorization: r.Header.Get("Authorization")}
}

type handlerFunc func(http.ResponseWriter, *http.Request, *middleware.Claims) error

// authenticated reicht die Token-Angaben weiter und übersetzt Fehler in Antworten.
// Unerwartete Fehler stehen im Protokoll, die Antwort bleibt allgemein.
func authenticated(logger zerolog.Logger, next handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r.Context())
		if claims == nil {
			errors.HandleError(w, errors.ErrUnauthorized)
			return
		}
		err := next(w, r, claims)
		if err == nil {
			return
		}
		var expected *errors.AppError
		if !stderrors.As(err, &expected) {
			logger.Error().Err(err).Str("method", r.Method).Str("path", r.URL.Path).Msg("request failed")
			err = errors.ErrInternal
		}
		errors.HandleError(w, err)
	}
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	return parseUUID(chi.URLParam(r, name))
}

func writePage(w http.ResponseWriter, items any, p pagination.Params, total int64) {
	response.SuccessWithMeta(w, items, response.Meta{Page: p.Page, PerPage: p.PerPage, Total: total})
}
