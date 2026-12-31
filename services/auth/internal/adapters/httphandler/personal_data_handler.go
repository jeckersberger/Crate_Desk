package httphandler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// PersonalDataRoutes: Auskunft und Anonymisieren, nur für Administratoren. Auch die
// Auskunft ist ein POST, damit das Protokoll festhält, wer sie abgerufen hat.
func PersonalDataRoutes(service *application.PersonalDataService) func(chi.Router) {
	return func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireRole("admin"))
			r.Post("/api/v1/users/{id}/disclosure", personalData(func(r *http.Request, req application.PersonalDataRequest) (any, error) {
				return service.Disclose(r.Context(), req)
			}))
			r.Post("/api/v1/users/{id}/anonymization/preview", personalData(func(r *http.Request, req application.PersonalDataRequest) (any, error) {
				return service.Preview(r.Context(), req)
			}))
			r.Post("/api/v1/users/{id}/anonymization", personalData(func(r *http.Request, req application.PersonalDataRequest) (any, error) {
				var body struct {
					Confirm string `json:"confirm"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					return nil, errors.ErrBadRequest
				}
				return nil, service.Anonymize(r.Context(), req, body.Confirm)
			}))
		})
	}
}

func personalData(run func(*http.Request, application.PersonalDataRequest) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r.Context())
		if claims == nil {
			errors.HandleError(w, errors.ErrUnauthorized)
			return
		}
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			errors.HandleError(w, errors.ErrBadRequest)
			return
		}
		result, err := run(r, application.PersonalDataRequest{TenantID: claims.TenantID, UserID: id, ActorID: claims.UserID, Authorization: r.Header.Get("Authorization")})
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if result == nil {
			response.NoContent(w)
			return
		}
		response.Success(w, result)
	}
}
