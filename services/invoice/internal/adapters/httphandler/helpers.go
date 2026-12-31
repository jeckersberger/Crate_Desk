package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

// call ist eine angemeldete Anfrage mit der Firma aus dem Token.
type call struct {
	*http.Request
	tenantID uuid.UUID
}

func (c call) authorization() string { return c.Header.Get("Authorization") }

func (c call) id(name string) (uuid.UUID, error) { return parseUUID(chi.URLParam(c.Request, name)) }

func (c call) decode(target any) error { return decodeBody(c.Request, target) }

func decodeBody(r *http.Request, target any) error {
	err := json.NewDecoder(r.Body).Decode(target)
	if err == nil {
		return nil
	}
	var tooLarge *http.MaxBytesError
	if stderrors.As(err, &tooLarge) {
		return errors.New("BODY_TOO_LARGE", "Die Anfrage ist zu groß.", http.StatusRequestEntityTooLarge)
	}
	return errors.Wrap(errors.ErrBadRequest, "Die Anfrage enthält ungültige oder zu große Werte.")
}

// optionalUUID liest eine Kennung aus der Abfrage; leer bedeutet kein Filter.
func (c call) optionalUUID(name string) (*uuid.UUID, error) {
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

// page ist eine Listenantwort mit Gesamtzahl.
type page struct {
	items any
	pagination.Params
	total int64
}

type pdfFile struct {
	name string
	data []byte
}

// xmlFile ist eine E-Rechnung zum Herunterladen.
type xmlFile struct {
	name string
	data []byte
}

type empty struct{}

// serve prüft die Anmeldung, ruft fn auf und schreibt Ergebnis oder Fehler.
func serve(w http.ResponseWriter, r *http.Request, logger zerolog.Logger, status int, fn func(call) (any, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	result, err := fn(call{r, claims.TenantID})
	if err != nil {
		fail(w, r, logger, err)
		return
	}
	switch value := result.(type) {
	case page:
		response.SuccessWithMeta(w, value.items, response.Meta{Page: value.Page, PerPage: value.PerPage, Total: value.total})
	case pdfFile:
		writeFile(w, value.name+".pdf", "application/pdf", value.data)
	case xmlFile:
		writeFile(w, value.name+".xml", "application/xml", value.data)
	case datevFile:
		writeDatev(w, value)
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

// fail protokolliert unerwartete Fehler; der Aufrufer sieht nur eine allgemeine Meldung.
func fail(w http.ResponseWriter, r *http.Request, logger zerolog.Logger, err error) {
	var appErr *errors.AppError
	if !stderrors.As(err, &appErr) {
		logger.Error().Err(err).Str("method", r.Method).Msg("request failed")
	}
	errors.HandleError(w, err)
}

func writeFile(w http.ResponseWriter, filename, mimeType string, data []byte) {
	name := strings.Map(func(char rune) rune {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '.' || char == '-' || char == '_' {
			return char
		}
		return '_'
	}, filename)
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
