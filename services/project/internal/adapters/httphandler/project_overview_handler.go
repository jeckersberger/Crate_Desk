package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ProjectOverviewRoutes serves the short project list for reports. It holds
// nothing the normal project list does not show, so every signed-in user may read it.
func ProjectOverviewRoutes(repo domain.ProjectOverviewRepository) func(chi.Router) {
	return func(r chi.Router) {
		r.Get("/api/v1/projects/overview", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.GetClaims(r.Context())
			if claims == nil {
				errors.HandleError(w, errors.ErrUnauthorized)
				return
			}
			list, err := repo.Overview(r.Context(), claims.TenantID)
			if err != nil {
				errors.HandleError(w, err)
				return
			}
			response.Success(w, list)
		})
		r.Get("/api/v1/projects/counts", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.GetClaims(r.Context())
			if claims == nil {
				errors.HandleError(w, errors.ErrUnauthorized)
				return
			}
			counts, err := repo.Counts(r.Context(), claims.TenantID)
			if err != nil {
				errors.HandleError(w, err)
				return
			}
			response.Success(w, counts)
		})
	}
}
