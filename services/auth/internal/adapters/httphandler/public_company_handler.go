package httphandler

import (
	stderrors "errors"
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// ShopCompany tells the web shop of the customer-service which company it is for.
func ShopCompany(companies domain.PublicCompanyRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		company, err := companies.ShopCompany(r.Context())
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		response.Success(w, company)
	}
}

// PublicCompany serves imprint, privacy notice and sign-in form without an account.
func PublicCompany(companies domain.PublicCompanyRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		company, err := companies.PublicCompany(r.Context())
		if err != nil && !stderrors.Is(err, errors.ErrNotFound) {
			errors.HandleError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		// Before the setup there is no company yet, which is not a failure.
		response.Success(w, company)
	}
}
