package httphandler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/auditlog"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type twoFactorBody struct {
	Challenge string `json:"challenge"`
	Password  string `json:"password"`
	Code      string `json:"code"`
}

// readTwoFactor liest die Anfrage und verlangt die genannten Felder.
func readTwoFactor(w http.ResponseWriter, r *http.Request, needs func(twoFactorBody) bool) (twoFactorBody, bool) {
	// Schlüssel, Codes und Zwischenkennungen gehören in keinen Zwischenspeicher.
	w.Header().Set("Cache-Control", "no-store")
	var body twoFactorBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !needs(body) {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Bitte alle Felder ausfüllen."))
		return body, false
	}
	return body, true
}

func withChallenge(b twoFactorBody) bool        { return b.Challenge != "" }
func withChallengeAndCode(b twoFactorBody) bool { return b.Challenge != "" && b.Code != "" }
func withPassword(b twoFactorBody) bool         { return b.Password != "" }
func withCode(b twoFactorBody) bool             { return b.Code != "" }
func withPasswordAndCode(b twoFactorBody) bool  { return b.Password != "" && b.Code != "" }

func loginSuccess(w http.ResponseWriter, result *application.LoginResult, step string) {
	auditlog.Default().Record(result.Tokens.AccessToken, auditlog.Event{Action: auditlog.ActionLogin, EntityType: "session", Step: step})
	body := map[string]interface{}{"tokens": result.Tokens, "user": toUserResponse(result.User)}
	if result.RecoveryCodes != nil {
		body["recovery_codes"] = result.RecoveryCodes
	}
	response.Success(w, body)
}

// LoginTwoFactor handles POST /api/v1/auth/login/two-factor.
func (h *AuthHandler) LoginTwoFactor(w http.ResponseWriter, r *http.Request) {
	body, ok := readTwoFactor(w, r, withChallengeAndCode)
	if !ok {
		return
	}
	result, err := h.authService.LoginTwoFactor(r.Context(), body.Challenge, body.Code, middleware.ClientIP(r), r.UserAgent())
	if err != nil {
		h.logger.Warn().Err(err).Str("ip", middleware.ClientIP(r)).Msg("second sign-in step failed")
		errors.HandleError(w, err)
		return
	}
	loginSuccess(w, result, "two-factor")
}

// LoginTwoFactorSetup handles POST /api/v1/auth/login/two-factor/setup.
func (h *AuthHandler) LoginTwoFactorSetup(w http.ResponseWriter, r *http.Request) {
	body, ok := readTwoFactor(w, r, withChallenge)
	if !ok {
		return
	}
	setup, err := h.authService.LoginTwoFactorSetup(r.Context(), body.Challenge)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, setup)
}

// LoginTwoFactorEnable handles POST /api/v1/auth/login/two-factor/enable.
func (h *AuthHandler) LoginTwoFactorEnable(w http.ResponseWriter, r *http.Request) {
	body, ok := readTwoFactor(w, r, withChallengeAndCode)
	if !ok {
		return
	}
	result, err := h.authService.LoginTwoFactorEnable(r.Context(), body.Challenge, body.Code, middleware.ClientIP(r), r.UserAgent())
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	// Ohne Zugangstoken protokolliert die Middleware nichts, deshalb hier.
	auditlog.Default().Record(result.Tokens.AccessToken, auditlog.Event{Action: auditlog.ActionExecute, EntityType: "auth", Step: "two-factor/enable"})
	loginSuccess(w, result, "two-factor")
}

// account führt eine Aktion am eigenen zweiten Schritt aus.
func (h *AuthHandler) account(w http.ResponseWriter, r *http.Request, action func(claims *middleware.Claims, session uuid.UUID) (any, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	result, err := action(claims, application.SessionIDFromClaims(claims))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if result == nil {
		response.NoContent(w)
		return
	}
	response.Success(w, result)
}

// TwoFactor handles GET /api/v1/auth/two-factor.
func (h *AuthHandler) TwoFactor(w http.ResponseWriter, r *http.Request) {
	h.account(w, r, func(claims *middleware.Claims, _ uuid.UUID) (any, error) {
		return h.authService.TwoFactorView(r.Context(), claims.TenantID, claims.UserID)
	})
}

// StartTwoFactor handles POST /api/v1/auth/two-factor/setup.
func (h *AuthHandler) StartTwoFactor(w http.ResponseWriter, r *http.Request) {
	if body, ok := readTwoFactor(w, r, withPassword); ok {
		h.account(w, r, func(claims *middleware.Claims, session uuid.UUID) (any, error) {
			return h.authService.StartTwoFactor(r.Context(), claims.TenantID, claims.UserID, session, body.Password)
		})
	}
}

// EnableTwoFactor handles POST /api/v1/auth/two-factor/enable.
func (h *AuthHandler) EnableTwoFactor(w http.ResponseWriter, r *http.Request) {
	if body, ok := readTwoFactor(w, r, withCode); ok {
		h.account(w, r, func(claims *middleware.Claims, session uuid.UUID) (any, error) {
			codes, err := h.authService.EnableTwoFactor(r.Context(), claims.TenantID, claims.UserID, session, body.Code)
			return map[string][]string{"recovery_codes": codes}, err
		})
	}
}

// RenewRecoveryCodes handles POST /api/v1/auth/two-factor/recovery-codes.
func (h *AuthHandler) RenewRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	if body, ok := readTwoFactor(w, r, withPasswordAndCode); ok {
		h.account(w, r, func(claims *middleware.Claims, session uuid.UUID) (any, error) {
			codes, err := h.authService.RenewRecoveryCodes(r.Context(), claims.TenantID, claims.UserID, session, body.Password, body.Code)
			return map[string][]string{"recovery_codes": codes}, err
		})
	}
}

// DisableTwoFactor handles POST /api/v1/auth/two-factor/disable.
func (h *AuthHandler) DisableTwoFactor(w http.ResponseWriter, r *http.Request) {
	if body, ok := readTwoFactor(w, r, withPasswordAndCode); ok {
		h.account(w, r, func(claims *middleware.Claims, session uuid.UUID) (any, error) {
			return nil, h.authService.DisableTwoFactor(r.Context(), claims.TenantID, claims.UserID, session, body.Password, body.Code)
		})
	}
}

// admin führt eine Aktion aus, die nur Administratoren zusteht.
func (h *AuthHandler) admin(w http.ResponseWriter, r *http.Request, action func(claims *middleware.Claims, session uuid.UUID) (any, error)) {
	h.account(w, r, func(claims *middleware.Claims, session uuid.UUID) (any, error) {
		if err := requireRole(claims, domain.RoleAdmin); err != nil {
			return nil, err
		}
		return action(claims, session)
	})
}

// TwoFactorPolicy handles GET /api/v1/auth/two-factor/policy.
func (h *AuthHandler) TwoFactorPolicy(w http.ResponseWriter, r *http.Request) {
	h.admin(w, r, func(claims *middleware.Claims, _ uuid.UUID) (any, error) {
		mandatory, err := h.authService.TwoFactorMandatory(r.Context(), claims.TenantID)
		return map[string]bool{"mandatory": mandatory}, err
	})
}

// SetTwoFactorPolicy handles PUT /api/v1/auth/two-factor/policy.
func (h *AuthHandler) SetTwoFactorPolicy(w http.ResponseWriter, r *http.Request) {
	h.admin(w, r, func(claims *middleware.Claims, _ uuid.UUID) (any, error) {
		var body struct {
			Mandatory *bool `json:"mandatory"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Mandatory == nil {
			return nil, errors.ErrBadRequest
		}
		return nil, h.authService.SetTwoFactorMandatory(r.Context(), claims.TenantID, *body.Mandatory)
	})
}

// TwoFactorUsers handles GET /api/v1/users/two-factor: wer den zweiten Schritt nutzt.
func (h *AuthHandler) TwoFactorUsers(w http.ResponseWriter, r *http.Request) {
	h.admin(w, r, func(claims *middleware.Claims, _ uuid.UUID) (any, error) {
		return h.authService.TwoFactorUsers(r.Context(), claims.TenantID)
	})
}

// ResetTwoFactor handles POST /api/v1/users/{id}/two-factor/reset.
func (h *AuthHandler) ResetTwoFactor(w http.ResponseWriter, r *http.Request) {
	if body, ok := readTwoFactor(w, r, withPassword); ok {
		h.admin(w, r, func(claims *middleware.Claims, session uuid.UUID) (any, error) {
			target, err := parseUUID(chi.URLParam(r, "id"))
			if err != nil {
				return nil, err
			}
			return nil, h.authService.ResetTwoFactor(r.Context(), claims.TenantID, claims.UserID, session, target, body.Password)
		})
	}
}
