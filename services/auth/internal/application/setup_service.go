package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// SetupInitRequest carries the setup token for initialization.
type SetupInitRequest struct {
	Token string `json:"token"`
}

// SetupCompleteRequest carries all data to complete the first-time setup.
type SetupCompleteRequest struct {
	Token    string       `json:"token"`
	Company  SetupCompany `json:"company"`
	Admin    SetupAdmin   `json:"admin"`
	Industry string       `json:"industry"`
}

// SetupCompany holds company information for setup.
type SetupCompany struct {
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

// SetupAdmin holds admin credentials for setup.
type SetupAdmin struct {
	Email     string `json:"email"`
	Password  string `json:"password"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// SetupService handles the initial system setup wizard.
type SetupService struct {
	setupRepo domain.SetupRepository
	logger    zerolog.Logger
}

// SetupStatus is the public state needed by the first-run UI.
type SetupStatus struct {
	IsCompleted   bool `json:"is_completed"`
	HasSetupState bool `json:"has_setup_state"`
	HasSetupToken bool `json:"has_setup_token"`
}

func (s *SetupService) Status(ctx context.Context) (SetupStatus, error) {
	state, err := s.setupRepo.GetState(ctx)
	if err != nil && err != domain.ErrSetupNotFound {
		return SetupStatus{}, fmt.Errorf("setup state lookup failed: %w", err)
	}
	if state == nil {
		return SetupStatus{}, nil
	}
	return SetupStatus{
		IsCompleted:   state.IsComplete,
		HasSetupState: true,
		HasSetupToken: state.TokenHash != "",
	}, nil
}

// NewSetupService creates a new SetupService.
func NewSetupService(
	setupRepo domain.SetupRepository,
	logger zerolog.Logger,
) *SetupService {
	return &SetupService{
		setupRepo: setupRepo,
		logger:    logger,
	}
}

// IssueToken opens the setup of an empty installation and returns its token. Only
// the hash is stored, so every start replaces a token that was not used yet.
// The token is empty once the setup is complete.
func (s *SetupService) IssueToken(ctx context.Context) (string, error) {
	state, err := s.setupRepo.GetState(ctx)
	if err != nil && err != domain.ErrSetupNotFound {
		return "", fmt.Errorf("setup state lookup failed: %w", err)
	}
	if state != nil && state.IsComplete {
		return "", nil
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("setup token generation failed: %w", err)
	}
	token := hex.EncodeToString(raw)
	if err := s.setupRepo.ReplaceState(ctx, &domain.SetupState{ID: uuid.New(), TokenHash: hashSetupToken(token)}); err != nil {
		return "", fmt.Errorf("setup state creation failed: %w", err)
	}
	return token, nil
}

// Init checks the token before the wizard asks for further details.
func (s *SetupService) Init(ctx context.Context, req SetupInitRequest) (bool, error) {
	state, err := s.setupRepo.GetState(ctx)
	if err != nil && err != domain.ErrSetupNotFound {
		s.logger.Error().Err(err).Msg("failed to get setup state")
		return false, fmt.Errorf("setup state lookup failed: %w", err)
	}
	if state != nil && state.IsComplete {
		return false, domain.ErrSetupComplete
	}
	if state == nil || hashSetupToken(req.Token) != state.TokenHash {
		return false, domain.ErrInvalidSetupToken
	}
	return true, nil
}

// Complete finishes the setup wizard: creates the tenant and admin user.
func (s *SetupService) Complete(ctx context.Context, req SetupCompleteRequest) (*domain.Tenant, *domain.User, error) {
	state, err := s.setupRepo.GetState(ctx)
	if err != nil && err != domain.ErrSetupNotFound {
		s.logger.Error().Err(err).Msg("failed to get setup state for completion")
		return nil, nil, fmt.Errorf("setup state lookup failed: %w", err)
	}
	if state != nil && state.IsComplete {
		return nil, nil, domain.ErrSetupComplete
	}

	// Verify token.
	if state == nil || hashSetupToken(req.Token) != state.TokenHash {
		return nil, nil, domain.ErrInvalidSetupToken
	}

	if err := req.validate(); err != nil {
		return nil, nil, err
	}
	passwordHash, err := HashPassword(req.Admin.Password)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to hash admin password")
		return nil, nil, fmt.Errorf("password hashing failed: %w", err)
	}

	now := time.Now()
	tenant := &domain.Tenant{
		ID:       uuid.New(),
		Name:     req.Company.Name,
		Slug:     req.Company.Slug,
		Email:    req.Company.Email,
		Phone:    req.Company.Phone,
		Industry: req.Industry,

		// Defaults of a new company; all of them can be changed in the settings.
		AddressCountry: "DE",
		Currency:       "EUR",
		Locale:         "de-DE",
		Timezone:       "Europe/Berlin",
		IsActive:       true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	user := &domain.User{
		ID:           uuid.New(),
		TenantID:     tenant.ID,
		Email:        req.Admin.Email,
		PasswordHash: passwordHash,
		FirstName:    req.Admin.FirstName,
		LastName:     req.Admin.LastName,
		Role:         "admin",
		IsActive:     true,
		FailedLogins: 0,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := s.setupRepo.Complete(ctx, state, tenant, user); err != nil {
		s.logger.Error().Err(err).Msg("failed to complete setup")
		return nil, nil, fmt.Errorf("setup completion failed: %w", err)
	}

	s.logger.Info().
		Str("tenant_id", tenant.ID.String()).
		Str("admin_email", user.Email).
		Msg("setup wizard completed")

	return tenant, user, nil
}

func hashSetupToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
