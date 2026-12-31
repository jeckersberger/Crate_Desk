package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/auditlog"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// UserResponse is the JSON-safe public representation of a user (no password hash).
type UserResponse struct {
	ID        uuid.UUID `json:"id"`
	TenantID  uuid.UUID `json:"tenant_id"`
	Email     string    `json:"email"`
	Username  string    `json:"username,omitempty"`
	FirstName string    `json:"first_name"`
	LastName  string    `json:"last_name"`
	Role      string    `json:"role"`
	Phone     string    `json:"phone,omitempty"`
	AvatarURL string    `json:"avatar_url,omitempty"`
	// Language of the interface, empty while the person has not chosen one.
	Language  string     `json:"language,omitempty"`
	IsActive  bool       `json:"is_active"`
	LastLogin *time.Time `json:"last_login,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	// MustChangePassword asks the client to have the start password replaced first.
	MustChangePassword bool `json:"must_change_password"`
	// AnonymizedAt: Die Personendaten wurden endgültig entfernt.
	AnonymizedAt *time.Time `json:"anonymized_at,omitempty"`
}

// toUserResponse converts a domain.User to the public UserResponse.
func toUserResponse(u *domain.User) UserResponse {
	return UserResponse{
		ID:        u.ID,
		TenantID:  u.TenantID,
		Email:     u.Email,
		Username:  u.Username,
		FirstName: u.FirstName,
		LastName:  u.LastName,
		Role:      u.Role,
		Phone:     u.Phone,
		AvatarURL: u.AvatarURL,
		Language:  u.Language,
		IsActive:  u.IsActive,
		LastLogin: u.LastLogin,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,

		MustChangePassword: u.MustChangePassword,
		AnonymizedAt:       u.AnonymizedAt,
	}
}

// AuthHandler handles authentication HTTP endpoints.
type AuthHandler struct {
	authService *application.AuthService
	userService *application.UserService
	tenantRepo  domain.TenantRepository
	logger      zerolog.Logger
}

// NewAuthHandler creates a new AuthHandler.
func NewAuthHandler(
	authService *application.AuthService,
	userService *application.UserService,
	tenantRepo domain.TenantRepository,
	logger zerolog.Logger,
) *AuthHandler {
	return &AuthHandler{
		authService: authService,
		userService: userService,
		tenantRepo:  tenantRepo,
		logger:      logger.With().Str("handler", "auth").Logger(),
	}
}

// loginBody is the JSON request body for the login endpoint.
type loginBody struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	TenantSlug string `json:"tenant_slug,omitempty"`
	TwoFactor  bool   `json:"two_factor,omitempty"`
}

// Login authenticates a user and returns a JWT token pair with user info, or a
// short-lived challenge when the account needs a second step.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var body loginBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if body.Email == "" || body.Password == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "E-Mail und Passwort sind erforderlich"))
		return
	}

	tenantID, err := h.resolveTenant(r, body.TenantSlug)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	req := application.LoginRequest{
		Email:    body.Email,
		Password: body.Password,

		TwoFactor: body.TwoFactor,
	}

	result, err := h.authService.Login(r.Context(), tenantID, req, middleware.ClientIP(r), r.UserAgent())
	if err != nil {
		h.logger.Warn().Err(err).Str("ip", middleware.ClientIP(r)).Msg("login failed")
		errors.HandleError(w, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	if result.Challenge != nil {
		response.Success(w, map[string]interface{}{"two_factor": result.Challenge})
		return
	}
	loginSuccess(w, result, "")
}

// refreshBody is the JSON request body for the refresh endpoint.
type refreshBody struct {
	RefreshToken string `json:"refresh_token"`
}

// Refresh exchanges a refresh token for a new token pair.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var body refreshBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if body.RefreshToken == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "refresh_token ist erforderlich"))
		return
	}

	tokens, err := h.authService.Refresh(r.Context(), application.RefreshRequest{
		RefreshToken: body.RefreshToken,
	})
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, tokens)
}

// logoutBody is the JSON request body for the logout endpoint.
type logoutBody struct {
	RefreshToken string `json:"refresh_token"`
}

// Logout revokes the given refresh token.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var body logoutBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if err := h.authService.Logout(r.Context(), body.RefreshToken); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

// Me returns the currently authenticated user's profile.
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	user, err := h.userService.GetByID(r.Context(), claims.UserID, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, toUserResponse(user))
}

// UpdateProfile updates the authenticated user's profile fields.
func (h *AuthHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.UpdateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	user, err := h.userService.UpdateProfile(r.Context(), claims.UserID, claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, toUserResponse(user))
}

// ChangePassword changes the authenticated user's password.
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.ChangePasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if req.OldPassword == "" || req.NewPassword == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Altes und neues Passwort sind erforderlich"))
		return
	}

	if err := h.authService.ChangePassword(r.Context(), claims.UserID, application.SessionIDFromClaims(claims), req); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

// forgotPasswordBody is the JSON request body for the forgot-password endpoint.
type forgotPasswordBody struct {
	Email      string `json:"email"`
	TenantSlug string `json:"tenant_slug,omitempty"`
}

// ForgotPassword initiates a password reset by generating a token.
// Always returns 200 OK to prevent email enumeration.
func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var body forgotPasswordBody
	if err := decodeRecoveryBody(r, &body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if !validateForgotBody(r, &body) {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Gültige E-Mail und Firmenkennung sind erforderlich"))
		return
	}

	tenantID, found, err := h.resolveRecoveryTenant(r, body.TenantSlug)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if !found {
		// Don't leak tenant existence — return success anyway.
		response.Success(w, map[string]string{
			"message": "Anfrage erhalten. Falls ein aktives Konto existiert, wird ein Reset-Link zugestellt.",
		})
		return
	}

	if err := h.authService.ForgotPassword(r.Context(), body.Email, tenantID); err != nil {
		errors.HandleError(w, err)
		return
	}

	// Always return success to prevent email enumeration.
	response.Success(w, map[string]string{
		"message": "Anfrage erhalten. Falls ein aktives Konto existiert, wird ein Reset-Link zugestellt.",
	})
}

// resetPasswordBody is the JSON request body for the reset-password endpoint.
type resetPasswordBody struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

// ResetPassword validates the reset token and sets a new password.
func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var body resetPasswordBody
	if err := decodeRecoveryBody(r, &body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if body.Token == "" || body.NewPassword == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Token und neues Passwort sind erforderlich"))
		return
	}

	if err := h.authService.ResetPassword(r.Context(), body.Token, body.NewPassword); err != nil {
		h.logger.Warn().Err(err).Msg("reset-password failed")
		errors.HandleError(w, err)
		return
	}

	response.Success(w, map[string]string{
		"message": "Passwort wurde erfolgreich zurückgesetzt.",
	})
}

// qrGenerateBody is the JSON request body for QR token generation.
type qrGenerateBody struct {
	UserID string `json:"user_id"`
}

// GenerateQRLogin creates a one-time QR login token. Requires JWT (admin action).
func (h *AuthHandler) GenerateQRLogin(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var body qrGenerateBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !stderrors.Is(err, io.EOF) {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	// Default to the requesting user's own ID if none specified.
	targetUserID := claims.UserID
	if body.UserID != "" {
		// Only admins may generate QR tokens for other users.
		if claims.Role != "admin" {
			errors.HandleError(w, errors.Wrap(errors.ErrForbidden,
				"Nur Administratoren dürfen QR-Tokens für andere Benutzer erstellen"))
			return
		}
		parsed, err := uuid.Parse(body.UserID)
		if err != nil {
			errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige user_id"))
			return
		}
		targetUserID = parsed
	}

	qrToken, err := h.authService.GenerateQRToken(r.Context(), claims.TenantID, targetUserID, claims.UserID, application.SessionIDFromClaims(claims))
	if err != nil {
		h.logger.Warn().Err(err).Msg("QR token generation failed")
		errors.HandleError(w, err)
		return
	}

	event := auditlog.Event{Action: auditlog.ActionExecute, EntityType: "session", Step: "qr-generate"}
	if targetUserID != claims.UserID {
		event.EntityID = &targetUserID
	}
	auditlog.Default().Record(bearerToken(r), event)
	response.Success(w, map[string]interface{}{
		"token":      qrToken.Token,
		"expires_at": qrToken.ExpiresAt,
	})
}

// QRLoginStatus reports whether the requesting user's one-time token is still
// pending, was redeemed, or expired.
func (h *AuthHandler) QRLoginStatus(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	status, err := h.authService.QRTokenStatus(r.Context(), claims.TenantID, claims.UserID, chi.URLParam(r, "token"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, map[string]interface{}{
		"status":   status,
		"redeemed": status == "redeemed",
	})
}

// qrLoginBody is the JSON request body for QR-based login.
type qrLoginBody struct {
	QRToken    string `json:"qr_token"`
	TenantSlug string `json:"tenant_slug,omitempty"`
}

// QRLogin exchanges a one-time QR token for JWT access and refresh tokens.
// No authentication required — the scanner app calls this after scanning.
func (h *AuthHandler) QRLogin(w http.ResponseWriter, r *http.Request) {
	var body qrLoginBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if body.QRToken == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "qr_token ist erforderlich"))
		return
	}

	tokens, user, err := h.authService.ValidateQRToken(
		r.Context(), body.QRToken, middleware.ClientIP(r), r.UserAgent(),
	)
	if err != nil {
		h.logger.Warn().Err(err).Msg("QR login failed")
		errors.HandleError(w, err)
		return
	}

	auditlog.Default().Record(tokens.AccessToken, auditlog.Event{Action: auditlog.ActionLogin, EntityType: "session", Step: "qr"})
	response.Success(w, map[string]interface{}{
		"tokens": tokens,
		"user":   toUserResponse(user),
	})
}

// resolveTenant looks up the tenant by slug. If the slug is empty, falls back
// to the X-Tenant-Slug header. Returns an error if no tenant can be resolved.
func (h *AuthHandler) resolveTenant(r *http.Request, slug string) (uuid.UUID, error) {
	ctx := r.Context()

	if slug == "" {
		slug = r.Header.Get("X-Tenant-Slug")
	}

	if slug == "" {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Firmenkennung ist erforderlich")
	}

	tenant, err := h.tenantRepo.GetBySlug(ctx, slug)
	if err != nil {
		return uuid.Nil, errors.Wrap(errors.ErrNotFound, "Firma nicht gefunden")
	}

	if !tenant.IsActive {
		return uuid.Nil, errors.Wrap(errors.ErrForbidden, "Diese Firma ist deaktiviert")
	}

	return tenant.ID, nil
}

// bearerToken returns the access token of an authenticated request.
func bearerToken(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token
}
