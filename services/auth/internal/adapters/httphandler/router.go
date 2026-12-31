package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// RouterOptions adds optional operational endpoints while preserving test wiring.
type RouterOptions struct {
	SMTP              *SMTPHandler
	Automation        *AutomationHandler
	Backup            *BackupHandler
	BackupCopy        *BackupCopyHandler
	RecoveryRateLimit func(http.Handler) http.Handler
	// SessionRateLimit covers renewing and ending sessions, which happens far more often than signing in.
	SessionRateLimit func(http.Handler) http.Handler
	// PasswordRateLimit counts password checks of a signed-in account.
	PasswordRateLimit func(http.Handler) http.Handler
	Version           string // deployed release, empty when not recorded
	Update            *UpdateHandler
	Company           domain.PublicCompanyRepository
	Logo              *LogoHandler
	// ServiceCredential opens the endpoints for other services.
	ServiceCredential string
	PersonalData      func(chi.Router)
}

// NewRouter creates and configures the chi router with all auth-service routes.
func NewRouter(
	authHandler *AuthHandler,
	userHandler *UserHandler,
	tenantHandler *TenantHandler,
	setupHandler *SetupHandler,
	configHandler *ConfigHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	rateLimitMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
	options ...RouterOptions,
) *chi.Mux {
	r := chi.NewRouter()
	var operational RouterOptions
	if len(options) > 0 {
		operational = options[0]
	}

	// Global middleware (order matters: outermost first).
	r.Use(recoveryMiddleware)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			limit := int64(1 << 20)
			switch request.URL.Path {
			case "/api/v1/system/backups/upload":
				limit = 512 << 20
			case "/api/v1/tenants/current/logo":
				limit = application.MaxLogoBytes + 1
			}
			middleware.MaxBodySize(limit)(next).ServeHTTP(w, request)
		})
	})
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	// Health endpoints (no auth required).
	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)
	if operational.SMTP != nil {
		r.Get("/internal/v1/tenant-smtp/{tenantID}", operational.SMTP.Internal)
	}
	if operational.Automation != nil {
		r.Route("/internal/v1/automation", operational.Automation.routes)
	}

	if operational.Company != nil {
		r.With(servicekey.Require(operational.ServiceCredential)).Get("/internal/v1/shop/company", ShopCompany(operational.Company))
	}

	r.With(servicekey.Require(operational.ServiceCredential)).Get("/internal/v1/companies/{tenantID}/modules", configHandler.Modules)

	// Setup endpoints (no auth required — used for initial bootstrap).
	r.Route("/api/v1/setup", func(r chi.Router) {
		r.Post("/init", setupHandler.Init)
		r.Post("/complete", setupHandler.Complete)
		r.Get("/status", setupHandler.Status)
	})

	// Auth endpoints (no JWT required, but rate-limited).
	r.Route("/api/v1/auth", func(r chi.Router) {
		r.With(rateLimitMiddleware).Post("/login", authHandler.Login)
		r.With(rateLimitMiddleware).Post("/login/two-factor", authHandler.LoginTwoFactor)
		r.With(rateLimitMiddleware).Post("/login/two-factor/setup", authHandler.LoginTwoFactorSetup)
		r.With(rateLimitMiddleware).Post("/login/two-factor/enable", authHandler.LoginTwoFactorEnable)
		sessionLimiter := orDefault(operational.SessionRateLimit, rateLimitMiddleware)
		r.With(sessionLimiter).Post("/refresh", authHandler.Refresh)
		// The refresh token itself is the credential, so a sign-out also ends the
		// session when the short-lived access token has already expired.
		r.With(sessionLimiter).Post("/logout", authHandler.Logout)
		r.With(rateLimitMiddleware).Post("/qr-login", authHandler.QRLogin)
		limiter := orDefault(operational.RecoveryRateLimit, rateLimitMiddleware)
		r.With(limiter).Post("/forgot-password", authHandler.ForgotPassword)
		r.With(limiter).Post("/reset-password", authHandler.ResetPassword)
		if operational.Company != nil {
			r.Get("/branding/company", PublicCompany(operational.Company))
		}
		if operational.Logo != nil {
			r.Get("/branding/logo", operational.Logo.Public)
		}
	})

	// Protected routes (JWT required).
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)

		// Auth — authenticated actions.
		r.Get("/api/v1/auth/me", authHandler.Me)
		passwordLimiter := orDefault(operational.PasswordRateLimit, rateLimitMiddleware)
		r.With(passwordLimiter).Put("/api/v1/auth/profile", authHandler.UpdateProfile)
		r.With(passwordLimiter).Put("/api/v1/auth/password", authHandler.ChangePassword)
		r.Get("/api/v1/auth/two-factor", authHandler.TwoFactor)
		r.With(passwordLimiter).Post("/api/v1/auth/two-factor/setup", authHandler.StartTwoFactor)
		r.With(passwordLimiter).Post("/api/v1/auth/two-factor/enable", authHandler.EnableTwoFactor)
		r.With(passwordLimiter).Post("/api/v1/auth/two-factor/disable", authHandler.DisableTwoFactor)
		r.With(passwordLimiter).Post("/api/v1/auth/two-factor/recovery-codes", authHandler.RenewRecoveryCodes)
		r.Get("/api/v1/auth/two-factor/policy", authHandler.TwoFactorPolicy)
		r.Put("/api/v1/auth/two-factor/policy", authHandler.SetTwoFactorPolicy)
		r.Get("/api/v1/auth/sessions", authHandler.ListSessions)
		r.Post("/api/v1/auth/sessions/revoke-others", authHandler.RevokeOtherSessions)
		r.Delete("/api/v1/auth/sessions/{id}", authHandler.RevokeSession)
		r.Post("/api/v1/auth/qr-generate", authHandler.GenerateQRLogin)
		// Compatibility for scanner frontends shipped before qr-generate was named.
		r.Post("/api/v1/auth/qr-token", authHandler.GenerateQRLogin)
		r.Get("/api/v1/auth/qr-status/{token}", authHandler.QRLoginStatus)

		if operational.PersonalData != nil {
			operational.PersonalData(r)
		}

		// Users — admin management.
		r.Route("/api/v1/users", func(r chi.Router) {
			r.Get("/", userHandler.List)
			r.Post("/", userHandler.Create)
			r.Get("/names", userHandler.ListNames)
			r.Get("/two-factor", authHandler.TwoFactorUsers)
			r.With(passwordLimiter).Post("/{id}/two-factor/reset", authHandler.ResetTwoFactor)
			r.Get("/{id}", userHandler.Get)
			r.Put("/{id}", userHandler.Update)
			r.Put("/{id}/role", userHandler.UpdateRole)
			r.Put("/{id}/activate", userHandler.Activate)
			r.Delete("/{id}", userHandler.Delete)
			r.Post("/invite", userHandler.Invite)
		})

		// Tenant — current tenant info.
		r.Get("/api/v1/tenants/current", tenantHandler.GetCurrent)
		r.Put("/api/v1/tenants/current", tenantHandler.Update)
		if operational.Logo != nil {
			r.Get("/api/v1/tenants/current/logo", operational.Logo.Get)
			r.Put("/api/v1/tenants/current/logo", operational.Logo.Save)
			r.Delete("/api/v1/tenants/current/logo", operational.Logo.Delete)
		}

		// Config — per-tenant configuration.
		r.Route("/api/v1/config", func(r chi.Router) {
			if operational.SMTP != nil {
				r.Get("/smtp", operational.SMTP.Get)
				r.Put("/smtp", operational.SMTP.Save)
				r.Post("/smtp-test", operational.SMTP.Test)
			}
			r.Get("/", configHandler.GetAll)
			r.Get("/{key}", configHandler.Get)
			r.Put("/{key}", configHandler.Set)
			r.Delete("/{key}", configHandler.Delete)
		})

		r.Get("/api/v1/system/version", Version(operational.Version))

		if operational.Update != nil {
			r.Get("/api/v1/system/update", operational.Update.Status)
			r.Post("/api/v1/system/update/check", operational.Update.Check)
		}

		if operational.Backup != nil {
			r.Route("/api/v1/system", func(r chi.Router) {
				r.Post("/backup", operational.Backup.Create)
				r.Get("/backups", operational.Backup.List)
				r.Get("/backups/schedule", operational.Backup.Schedule)
				r.Post("/backups/upload", operational.Backup.Upload)
				r.Get("/backups/{filename}", operational.Backup.Download)
				r.Delete("/backups/{filename}", operational.Backup.Delete)
				if operational.BackupCopy != nil {
					operational.BackupCopy.Routes(r)
				}
			})
		}
	})

	return r
}

func orDefault(chosen, fallback func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	if chosen != nil {
		return chosen
	}
	return fallback
}
