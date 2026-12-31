package httphandler

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
)

// PersonalDataRoutes: Auskunft und Anonymisieren, nur für Administratoren. Auch die
// Auskunft ist ein POST, damit das Protokoll festhält, wer sie abgerufen hat.
func PersonalDataRoutes(service *application.PersonalDataService) func(chi.Router) {
	return func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireRole("admin"))
			r.Post("/api/v1/customers/{id}/disclosure", personalData(service.DiscloseCustomer))
			r.Post("/api/v1/customers/{id}/anonymization/preview", personalData(service.PreviewCustomer))
			r.Post("/api/v1/customers/{id}/anonymization", anonymize(service.AnonymizeCustomer))
			r.Post("/api/v1/contacts/{id}/disclosure", personalData(service.DiscloseContact))
			r.Post("/api/v1/contacts/{id}/anonymization/preview", personalData(service.PreviewContact))
			r.Post("/api/v1/contacts/{id}/anonymization", anonymize(service.AnonymizeContact))
		})
	}
}

func personalDataRequest(r *http.Request) (application.Request, error) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		return application.Request{}, errors.ErrUnauthorized
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	return application.Request{TenantID: claims.TenantID, ID: id, Authorization: r.Header.Get("Authorization")}, err
}

func personalData[T any](run func(context.Context, application.Request) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := personalDataRequest(r)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		result, err := run(r.Context(), req)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		response.Success(w, result)
	}
}

func anonymize(run func(context.Context, application.Request, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := personalDataRequest(r)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		var body struct {
			Confirm string `json:"confirm"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			errors.HandleError(w, errors.ErrBadRequest)
			return
		}
		if err := run(r.Context(), req, body.Confirm); err != nil {
			errors.HandleError(w, err)
			return
		}
		response.NoContent(w)
	}
}
