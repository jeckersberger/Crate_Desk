package httphandler

import (
	"crypto/rand"
	"encoding/json"
	"math/big"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// UserHandler handles admin user management HTTP endpoints.
type UserHandler struct {
	userService *application.UserService
	logger      zerolog.Logger
}

// NewUserHandler creates a new UserHandler.
func NewUserHandler(userService *application.UserService, logger zerolog.Logger) *UserHandler {
	return &UserHandler{
		userService: userService,
		logger:      logger.With().Str("handler", "user").Logger(),
	}
}

// List returns a paginated list of users for the current tenant.
func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	if err := requireRole(claims, domain.RoleAdmin, domain.RoleManager); err != nil {
		errors.HandleError(w, err)
		return
	}

	p := pagination.Parse(r)

	users, total, err := h.userService.List(r.Context(), claims.TenantID, p.Page, p.PerPage)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	out := make([]UserResponse, 0, len(users))
	for _, u := range users {
		out = append(out, toUserResponse(u))
	}

	meta := response.Meta{
		Page:    p.Page,
		PerPage: p.PerPage,
		Total:   total,
	}

	response.SuccessWithMeta(w, out, meta)
}

// ListNames returns id and name of all active users, for example to choose the
// person responsible for a task. Freelancers (viewer) get no list of colleagues.
func (h *UserHandler) ListNames(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	if err := requireRole(claims, domain.RoleAdmin, domain.RoleManager, domain.RoleUser); err != nil {
		errors.HandleError(w, err)
		return
	}
	names, err := h.userService.ListNames(r.Context(), claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, names)
}

// Get returns a single user by ID.
func (h *UserHandler) Get(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	userID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	// Everyone may read the own account; other accounts need the same role as the list.
	if userID != claims.UserID {
		if err := requireRole(claims, domain.RoleAdmin, domain.RoleManager); err != nil {
			errors.HandleError(w, err)
			return
		}
	}

	user, err := h.userService.GetByID(r.Context(), userID, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, toUserResponse(user))
}

// Create creates a new user in the current tenant. Requires admin role.
func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	if err := requireRole(claims, domain.RoleAdmin); err != nil {
		errors.HandleError(w, err)
		return
	}

	var req application.CreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if req.Email == "" || req.Password == "" || req.FirstName == "" || req.LastName == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest,
			"E-Mail, Passwort, Vorname und Nachname sind erforderlich"))
		return
	}

	user, err := h.userService.Create(r.Context(), claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, toUserResponse(user))
}

// Update updates an existing user's profile. Requires admin role.
func (h *UserHandler) Update(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	if err := requireRole(claims, domain.RoleAdmin); err != nil {
		errors.HandleError(w, err)
		return
	}

	userID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	var req application.UpdateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	user, err := h.userService.Update(r.Context(), userID, claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, toUserResponse(user))
}

// UpdateRole changes a user's role. Requires admin.
func (h *UserHandler) UpdateRole(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	if err := requireRole(claims, domain.RoleAdmin); err != nil {
		errors.HandleError(w, err)
		return
	}

	userID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	var req application.UpdateRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if req.Role == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Rolle ist erforderlich"))
		return
	}

	if err := h.userService.UpdateRole(r.Context(), userID, claims.TenantID, req); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

// Delete soft-deletes (deactivates) a user. Requires admin.
func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	if err := requireRole(claims, domain.RoleAdmin); err != nil {
		errors.HandleError(w, err)
		return
	}

	userID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if userID == claims.UserID {
		errors.HandleError(w, domain.ErrSelfDeactivation)
		return
	}

	if err := h.userService.Deactivate(r.Context(), userID, claims.TenantID); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

// Activate restores an inactive user's access. Requires admin.
func (h *UserHandler) Activate(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	if err := requireRole(claims, domain.RoleAdmin); err != nil {
		errors.HandleError(w, err)
		return
	}

	userID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	if err := h.userService.Activate(r.Context(), userID, claims.TenantID); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

// inviteBody is the JSON request body for user invitations.
type inviteBody struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Role      string `json:"role"`
}

// Invite creates a new user with a temporary password. The admin receives
// the credentials and forwards them to the invitee.
func (h *UserHandler) Invite(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	if err := requireRole(claims, domain.RoleAdmin); err != nil {
		errors.HandleError(w, err)
		return
	}

	var body inviteBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if body.Email == "" || body.FirstName == "" || body.LastName == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "E-Mail, Vorname und Nachname sind erforderlich"))
		return
	}
	if body.Role == "" {
		body.Role = domain.RoleUser
	}

	// Generate a temporary password (12 chars, alphanumeric).
	tempPassword := generateTempPassword()

	user, err := h.userService.Create(r.Context(), claims.TenantID, application.CreateUserRequest{
		Email:     body.Email,
		Password:  tempPassword,
		FirstName: body.FirstName,
		LastName:  body.LastName,
		Role:      body.Role,

		StartPassword: true,
	})
	if err != nil {
		h.logger.Warn().Err(err).Msg("invite failed")
		errors.HandleError(w, err)
		return
	}

	h.logger.Info().
		Str("invited_by", claims.UserID.String()).
		Str("invited_user", user.ID.String()).
		Msg("user invited")

	response.Created(w, map[string]interface{}{
		"user":           toUserResponse(user),
		"temp_password":  tempPassword,
		"must_change_pw": true,
	})
}

// generateTempPassword creates a random 12-character alphanumeric password.
func generateTempPassword() string {
	const chars = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"
	b := make([]byte, 12)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		b[i] = chars[n.Int64()]
	}
	return string(b)
}

// requireRole checks that the caller's role is one of the allowed roles.
func requireRole(claims *middleware.Claims, allowed ...string) error {
	for _, role := range allowed {
		if claims.Role == role {
			return nil
		}
	}
	return domain.ErrInsufficientRole
}

// parseUUID parses a string into a uuid.UUID, returning an AppError on failure.
func parseUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Ungültige UUID: "+raw)
	}
	return id, nil
}
