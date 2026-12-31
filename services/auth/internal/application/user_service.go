package application

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// CreateUserRequest holds the data for creating a new user.
type CreateUserRequest struct {
	Email     string `json:"email"`
	Password  string `json:"password"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Role      string `json:"role"`
	Phone     string `json:"phone,omitempty"`
	// StartPassword marks a generated password that has to be replaced at the first sign-in.
	StartPassword bool `json:"-"`
}

// UpdateUserRequest holds optional fields for patching a user profile.
type UpdateUserRequest struct {
	Email     *string `json:"email,omitempty"`
	FirstName *string `json:"first_name,omitempty"`
	LastName  *string `json:"last_name,omitempty"`
	Phone     *string `json:"phone,omitempty"`
	AvatarURL *string `json:"avatar_url,omitempty"`
}

// UpdateProfileRequest is a change of the own account. The e-mail address is the
// key to the account, so changing it needs the current password.
type UpdateProfileRequest struct {
	UpdateUserRequest
	CurrentPassword string  `json:"current_password,omitempty"`
	Language        *string `json:"language,omitempty"`
}

// UpdateRoleRequest holds the new role for a user.
type UpdateRoleRequest struct {
	Role string `json:"role"`
}

// languageCode is the short form of a language, for example "en" or "pt-BR".
var languageCode = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

// UserService handles admin user management operations.
type UserService struct {
	userRepo domain.UserRepository
	mail     AccountMailer
	logger   zerolog.Logger
}

// AccountMailer tells the previous address that an account now uses another one.
type AccountMailer interface {
	EmailChanged(tenantID uuid.UUID, previous, current string)
}

// SetMailer installs the notice about changed addresses.
func (s *UserService) SetMailer(mail AccountMailer) { s.mail = mail }

// NewUserService creates a new UserService.
func NewUserService(userRepo domain.UserRepository, logger zerolog.Logger) *UserService {
	return &UserService{
		userRepo: userRepo,
		logger:   logger,
	}
}

// List returns a paginated list of users for a tenant.
func (s *UserService) List(ctx context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.User, int64, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 100 {
		perPage = 20
	}

	users, total, err := s.userRepo.List(ctx, tenantID, page, perPage)
	if err != nil {
		s.logger.Error().Err(err).Str("tenant_id", tenantID.String()).Msg("failed to list users")
		return nil, 0, fmt.Errorf("listing users failed: %w", err)
	}
	return users, total, nil
}

// GetByID returns a single user by ID, scoped to a tenant.
func (s *UserService) GetByID(ctx context.Context, userID, tenantID uuid.UUID) (*domain.User, error) {
	user, err := s.userRepo.GetByIDAndTenant(ctx, userID, tenantID)
	if err != nil {
		s.logger.Error().Err(err).Str("user_id", userID.String()).Msg("failed to get user")
		return nil, domain.ErrUserNotFound
	}
	return user, nil
}

// Create validates the request, hashes the password, and persists a new user.
func (s *UserService) Create(ctx context.Context, tenantID uuid.UUID, req CreateUserRequest) (*domain.User, error) {
	req.normalize()
	if err := validateUserFields(userFields{&req.Email, &req.FirstName, &req.LastName, &req.Phone, nil}); err != nil {
		return nil, err
	}
	if err := validatePassword(req.Password); err != nil {
		return nil, err
	}
	if !isValidRole(req.Role) {
		return nil, domain.ErrInvalidRole
	}

	passwordHash, err := HashPassword(req.Password)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to hash password")
		return nil, fmt.Errorf("password hashing failed: %w", err)
	}

	now := time.Now()
	user := &domain.User{
		ID:                 uuid.New(),
		TenantID:           tenantID,
		Email:              req.Email,
		PasswordHash:       passwordHash,
		FirstName:          req.FirstName,
		LastName:           req.LastName,
		Role:               req.Role,
		Phone:              req.Phone,
		IsActive:           true,
		MustChangePassword: req.StartPassword,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		s.logger.Error().Err(err).Str("email", req.Email).Msg("failed to create user")
		return nil, fmt.Errorf("user creation failed: %w", err)
	}

	s.logger.Info().
		Str("user_id", user.ID.String()).
		Str("email", user.Email).
		Str("role", user.Role).
		Msg("user created")

	return user, nil
}

// UpdateProfile changes the own account.
func (s *UserService) UpdateProfile(ctx context.Context, userID, tenantID uuid.UUID, req UpdateProfileRequest) (*domain.User, error) {
	req.normalize()
	if req.Language != nil && !languageCode.MatchString(*req.Language) {
		return nil, domain.ErrInvalidLanguage
	}
	if req.Email != nil {
		user, err := s.userRepo.GetByIDAndTenant(ctx, userID, tenantID)
		if err != nil {
			return nil, domain.ErrUserNotFound
		}
		if *req.Email != user.Email && !VerifyPassword(user.PasswordHash, req.CurrentPassword) {
			return nil, domain.ErrPasswordNeeded
		}
	}
	return s.update(ctx, userID, tenantID, req.UpdateUserRequest, req.Language)
}

// Update patches non-nil fields on an existing user, scoped to a tenant.
func (s *UserService) Update(ctx context.Context, userID, tenantID uuid.UUID, req UpdateUserRequest) (*domain.User, error) {
	return s.update(ctx, userID, tenantID, req, nil)
}

func (s *UserService) update(ctx context.Context, userID, tenantID uuid.UUID, req UpdateUserRequest, language *string) (*domain.User, error) {
	user, err := s.userRepo.GetByIDAndTenant(ctx, userID, tenantID)
	if err != nil {
		s.logger.Error().Err(err).Str("user_id", userID.String()).Msg("user not found for update")
		return nil, domain.ErrUserNotFound
	}
	if user.AnonymizedAt != nil {
		return nil, domain.ErrUserAnonymized
	}

	req.normalize()
	if err := validateUserFields(userFields(req)); err != nil {
		return nil, err
	}

	previousEmail := user.Email
	if req.Email != nil {
		user.Email = *req.Email
	}
	if req.FirstName != nil {
		user.FirstName = *req.FirstName
	}
	if req.LastName != nil {
		user.LastName = *req.LastName
	}
	if req.Phone != nil {
		user.Phone = *req.Phone
	}
	if req.AvatarURL != nil {
		user.AvatarURL = *req.AvatarURL
	}
	if language != nil {
		user.Language = *language
	}
	user.UpdatedAt = time.Now()

	if err := s.userRepo.Update(ctx, user); err != nil {
		s.logger.Error().Err(err).Str("user_id", userID.String()).Msg("failed to update user")
		return nil, fmt.Errorf("user update failed: %w", err)
	}

	if s.mail != nil && user.Email != previousEmail {
		s.mail.EmailChanged(tenantID, previousEmail, user.Email)
	}
	s.logger.Info().Str("user_id", userID.String()).Msg("user updated")
	return user, nil
}

// ListNames returns the active users of a tenant with their display name only.
func (s *UserService) ListNames(ctx context.Context, tenantID uuid.UUID) ([]domain.UserName, error) {
	return s.userRepo.ListNames(ctx, tenantID)
}

// UpdateRole changes the role for a user after validating it, scoped to a tenant.
func (s *UserService) UpdateRole(ctx context.Context, userID, tenantID uuid.UUID, req UpdateRoleRequest) error {
	if !isValidRole(req.Role) {
		return domain.ErrInvalidRole
	}

	if err := s.userRepo.SetAccess(ctx, tenantID, userID, domain.AccessChange{Role: &req.Role}); err != nil {
		return fmt.Errorf("role update failed: %w", err)
	}
	s.logger.Info().Str("user_id", userID.String()).Str("new_role", req.Role).Msg("user role updated")
	return nil
}

// Deactivate blocks a user and ends all of the user's sessions.
func (s *UserService) Deactivate(ctx context.Context, userID, tenantID uuid.UUID) error {
	return s.setActive(ctx, userID, tenantID, false)
}

// Activate restores login access for an inactive user, scoped to a tenant.
func (s *UserService) Activate(ctx context.Context, userID, tenantID uuid.UUID) error {
	return s.setActive(ctx, userID, tenantID, true)
}

func (s *UserService) setActive(ctx context.Context, userID, tenantID uuid.UUID, active bool) error {
	if err := s.userRepo.SetAccess(ctx, tenantID, userID, domain.AccessChange{Active: &active}); err != nil {
		return fmt.Errorf("user activation change failed: %w", err)
	}
	s.logger.Info().Str("user_id", userID.String()).Bool("active", active).Msg("user access changed")
	return nil
}

// isValidRole checks whether the given role is allowed.
func isValidRole(role string) bool {
	switch role {
	case "admin", "manager", "user", "viewer":
		return true
	}
	return false
}
