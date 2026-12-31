// Package servicekey protects endpoints that only other services may call.
package servicekey

import (
	"crypto/subtle"
	"net/http"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Header carries the shared secret of the services.
const Header = "X-Service-Credential"

// MinLength matches the requirement of the other service credentials.
const MinLength = 32

// Require admits calls with the credential. Without a usable credential the
// endpoints stay closed.
func Require(credential string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(credential) < MinLength || subtle.ConstantTimeCompare([]byte(r.Header.Get(Header)), []byte(credential)) != 1 {
				apperrors.HandleError(w, apperrors.ErrUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
