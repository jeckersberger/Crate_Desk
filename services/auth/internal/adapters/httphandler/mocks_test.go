package httphandler_test

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// --- Mock Repositories ---

type mockUserRepo struct {
	users map[uuid.UUID]*domain.User
}

func newMockUserRepo() *mockUserRepo {
	return &mockUserRepo{users: make(map[uuid.UUID]*domain.User)}
}

func (m *mockUserRepo) Create(_ context.Context, user *domain.User) error {
	for _, u := range m.users {
		if u.Email == user.Email && u.TenantID == user.TenantID {
			return domain.ErrEmailTaken
		}
	}
	user.CreatedAt = time.Now()
	user.UpdatedAt = time.Now()
	m.users[user.ID] = user
	return nil
}

func (m *mockUserRepo) GetByID(_ context.Context, id uuid.UUID) (*domain.User, error) {
	if u, ok := m.users[id]; ok {
		return u, nil
	}
	return nil, domain.ErrUserNotFound
}

func (m *mockUserRepo) GetByIDAndTenant(_ context.Context, id, tenantID uuid.UUID) (*domain.User, error) {
	if u, ok := m.users[id]; ok && u.TenantID == tenantID {
		return u, nil
	}
	return nil, domain.ErrUserNotFound
}

func (m *mockUserRepo) GetByEmail(_ context.Context, tenantID uuid.UUID, email string) (*domain.User, error) {
	for _, u := range m.users {
		if u.Email == email && u.TenantID == tenantID {
			return u, nil
		}
	}
	return nil, domain.ErrUserNotFound
}

func (m *mockUserRepo) List(_ context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.User, int64, error) {
	var result []*domain.User
	for _, u := range m.users {
		if u.TenantID == tenantID {
			result = append(result, u)
		}
	}
	total := int64(len(result))
	start := (page - 1) * perPage
	if start >= len(result) {
		return nil, total, nil
	}
	end := start + perPage
	if end > len(result) {
		end = len(result)
	}
	return result[start:end], total, nil
}

func (m *mockUserRepo) ListNames(_ context.Context, tenantID uuid.UUID) ([]domain.UserName, error) {
	names := []domain.UserName{}
	for _, u := range m.users {
		if u.TenantID == tenantID && u.IsActive {
			names = append(names, domain.UserName{ID: u.ID, Name: u.FullName()})
		}
	}
	return names, nil
}

func (m *mockUserRepo) Update(_ context.Context, user *domain.User) error {
	if _, ok := m.users[user.ID]; !ok {
		return domain.ErrUserNotFound
	}
	user.UpdatedAt = time.Now()
	m.users[user.ID] = user
	return nil
}

func (m *mockUserRepo) UpdatePassword(_ context.Context, userID uuid.UUID, hash string) error {
	if u, ok := m.users[userID]; ok {
		u.PasswordHash = hash
		u.MustChangePassword = false
		return nil
	}
	return domain.ErrUserNotFound
}

func (m *mockUserRepo) IncrementFailedLogins(_ context.Context, userID uuid.UUID) (int, error) {
	if u, ok := m.users[userID]; ok {
		u.FailedLogins++
		return u.FailedLogins, nil
	}
	return 0, domain.ErrUserNotFound
}

func (m *mockUserRepo) ResetFailedLogins(_ context.Context, userID uuid.UUID) error {
	if u, ok := m.users[userID]; ok {
		u.FailedLogins = 0
		return nil
	}
	return domain.ErrUserNotFound
}

func (m *mockUserRepo) LockUntil(_ context.Context, userID uuid.UUID, lockedUntil time.Time) error {
	if u, ok := m.users[userID]; ok {
		u.LockedUntil = &lockedUntil
		return nil
	}
	return domain.ErrUserNotFound
}

func (m *mockUserRepo) UpdateLastLogin(_ context.Context, userID uuid.UUID) error {
	if u, ok := m.users[userID]; ok {
		now := time.Now()
		u.LastLogin = &now
		return nil
	}
	return domain.ErrUserNotFound
}

func (m *mockUserRepo) SetAccess(_ context.Context, tenantID, userID uuid.UUID, change domain.AccessChange) error {
	u, ok := m.users[userID]
	if !ok || u.TenantID != tenantID {
		return domain.ErrUserNotFound
	}
	if change.Role != nil {
		u.Role = *change.Role
	}
	if change.Active != nil {
		u.IsActive = *change.Active
	}
	return nil
}

func (m *mockUserRepo) CountByTenant(_ context.Context, tenantID uuid.UUID) (int64, error) {
	var count int64
	for _, u := range m.users {
		if u.TenantID == tenantID {
			count++
		}
	}
	return count, nil
}

// --- Mock Session Repo ---

type mockSessionRepo struct {
	sessions map[uuid.UUID]*domain.Session
}

func newMockSessionRepo() *mockSessionRepo {
	return &mockSessionRepo{sessions: make(map[uuid.UUID]*domain.Session)}
}

func (m *mockSessionRepo) Create(_ context.Context, s *domain.Session) error {
	m.sessions[s.ID] = s
	return nil
}

func (m *mockSessionRepo) GetByTokenHash(_ context.Context, hash string) (*domain.Session, error) {
	for _, s := range m.sessions {
		if s.TokenHash == hash && s.IsActive {
			return s, nil
		}
	}
	return nil, domain.ErrSessionExpired
}

func (m *mockSessionRepo) Deactivate(_ context.Context, id uuid.UUID) error {
	if s, ok := m.sessions[id]; ok {
		s.IsActive = false
		return nil
	}
	return nil
}

func (m *mockSessionRepo) DeactivateAllForUser(_ context.Context, userID uuid.UUID) error {
	for _, s := range m.sessions {
		if s.UserID == userID {
			s.IsActive = false
		}
	}
	return nil
}

func (m *mockSessionRepo) UpdateLastActivity(_ context.Context, id uuid.UUID) error {
	return nil
}

func (m *mockSessionRepo) RotateTokenHash(_ context.Context, id uuid.UUID, oldHash, newHash string) (bool, error) {
	s, ok := m.sessions[id]
	if !ok || !s.IsActive || s.TokenHash != oldHash {
		return false, nil
	}
	s.TokenHash = newHash
	return true, nil
}

func (m *mockSessionRepo) KnownAddress(_ context.Context, userID uuid.UUID, address string, since time.Time) (bool, error) {
	for _, s := range m.sessions {
		if s.UserID == userID && s.IPAddress == address && !s.CreatedAt.Before(since) {
			return true, nil
		}
	}
	return false, nil
}

func (m *mockSessionRepo) ListActiveForUser(_ context.Context, userID uuid.UUID) ([]*domain.Session, error) {
	var out []*domain.Session
	for _, s := range m.sessions {
		if s.UserID == userID && s.IsActive {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *mockSessionRepo) DeactivateForUser(_ context.Context, userID, sessionID uuid.UUID) (bool, error) {
	s, ok := m.sessions[sessionID]
	if !ok || s.UserID != userID || !s.IsActive {
		return false, nil
	}
	s.IsActive = false
	return true, nil
}

func (m *mockSessionRepo) DeactivateOthers(_ context.Context, userID, keep uuid.UUID) (int64, error) {
	var count int64
	for _, s := range m.sessions {
		if s.UserID == userID && s.ID != keep && s.IsActive {
			s.IsActive = false
			count++
		}
	}
	return count, nil
}

func (m *mockSessionRepo) CleanupExpired(_ context.Context) (int64, error) {
	return 0, nil
}

// --- Mock Tenant Repo ---

type mockTenantRepo struct {
	tenants map[uuid.UUID]*domain.Tenant
}

func newMockTenantRepo() *mockTenantRepo {
	return &mockTenantRepo{tenants: make(map[uuid.UUID]*domain.Tenant)}
}

func (m *mockTenantRepo) Create(_ context.Context, t *domain.Tenant) error {
	m.tenants[t.ID] = t
	return nil
}

func (m *mockTenantRepo) GetByID(_ context.Context, id uuid.UUID) (*domain.Tenant, error) {
	if t, ok := m.tenants[id]; ok {
		return t, nil
	}
	return nil, domain.ErrTenantNotFound
}

func (m *mockTenantRepo) GetBySlug(_ context.Context, slug string) (*domain.Tenant, error) {
	for _, t := range m.tenants {
		if t.Slug == slug {
			return t, nil
		}
	}
	return nil, domain.ErrTenantNotFound
}

func (m *mockTenantRepo) Update(_ context.Context, t *domain.Tenant) error {
	m.tenants[t.ID] = t
	return nil
}

func (m *mockTenantRepo) SlugExists(_ context.Context, slug string) (bool, error) {
	for _, t := range m.tenants {
		if t.Slug == slug {
			return true, nil
		}
	}
	return false, nil
}

// --- Mock QR Login Repo ---

type mockQRLoginRepo struct {
	tokens map[uuid.UUID]*domain.QRLoginToken
}

func newMockQRLoginRepo() *mockQRLoginRepo {
	return &mockQRLoginRepo{tokens: make(map[uuid.UUID]*domain.QRLoginToken)}
}

func (m *mockQRLoginRepo) Create(_ context.Context, t *domain.QRLoginToken) error {
	m.tokens[t.ID] = t
	return nil
}

func (m *mockQRLoginRepo) GetByToken(_ context.Context, token string) (*domain.QRLoginToken, error) {
	for _, t := range m.tokens {
		if t.Token == token {
			return t, nil
		}
	}
	return nil, domain.ErrQRTokenInvalid
}

func (m *mockQRLoginRepo) GetAnyByToken(_ context.Context, token string) (*domain.QRLoginToken, error) {
	for _, t := range m.tokens {
		if t.Token == token {
			return t, nil
		}
	}
	return nil, domain.ErrQRTokenInvalid
}

func (m *mockQRLoginRepo) MarkUsed(_ context.Context, id uuid.UUID) error {
	if t, ok := m.tokens[id]; ok {
		t.Used = true
		return nil
	}
	return nil
}

func (m *mockQRLoginRepo) ClaimToken(_ context.Context, token string) (*domain.QRLoginToken, error) {
	for _, t := range m.tokens {
		if t.Token == token && !t.Used && t.ExpiresAt.After(time.Now()) {
			t.Used = true
			return t, nil
		}
	}
	return nil, domain.ErrQRTokenInvalid
}

// --- Mock Password Reset Repo ---

type mockPasswordResetRepo struct {
	tokens map[uuid.UUID]*domain.PasswordResetToken
}

func newMockPasswordResetRepo() *mockPasswordResetRepo {
	return &mockPasswordResetRepo{tokens: make(map[uuid.UUID]*domain.PasswordResetToken)}
}

func (m *mockPasswordResetRepo) Create(_ context.Context, t *domain.PasswordResetToken) error {
	m.tokens[t.ID] = t
	return nil
}

func (m *mockPasswordResetRepo) GetByTokenHash(_ context.Context, hash string) (*domain.PasswordResetToken, error) {
	for _, t := range m.tokens {
		if t.TokenHash == hash {
			return t, nil
		}
	}
	return nil, domain.ErrResetTokenInvalid
}

func (m *mockPasswordResetRepo) MarkUsed(_ context.Context, id uuid.UUID) error {
	if t, ok := m.tokens[id]; ok {
		t.Used = true
		return nil
	}
	return nil
}

// --- Mock Config Repo ---

type mockConfigRepo struct {
	configs map[string]json.RawMessage
}

func newMockConfigRepo() *mockConfigRepo {
	return &mockConfigRepo{configs: make(map[string]json.RawMessage)}
}

func (m *mockConfigRepo) Get(_ context.Context, _ uuid.UUID, key string) (*domain.TenantConfig, error) {
	if v, ok := m.configs[key]; ok {
		return &domain.TenantConfig{Key: key, Value: v}, nil
	}
	return nil, domain.ErrUserNotFound
}

func (m *mockConfigRepo) GetAll(_ context.Context, _ uuid.UUID) ([]*domain.TenantConfig, error) {
	var result []*domain.TenantConfig
	for k, v := range m.configs {
		result = append(result, &domain.TenantConfig{Key: k, Value: v})
	}
	return result, nil
}

func (m *mockConfigRepo) Set(_ context.Context, _ uuid.UUID, key string, value json.RawMessage) error {
	m.configs[key] = value
	return nil
}

func (m *mockConfigRepo) Delete(_ context.Context, _ uuid.UUID, key string) error {
	delete(m.configs, key)
	return nil
}

// --- Mock Setup Repo ---

type mockSetupRepo struct {
	state   *domain.SetupState
	tenants *mockTenantRepo
	users   *mockUserRepo
}

func newMockSetupRepo(tenants *mockTenantRepo, users *mockUserRepo) *mockSetupRepo {
	return &mockSetupRepo{tenants: tenants, users: users}
}

func (m *mockSetupRepo) GetState(_ context.Context) (*domain.SetupState, error) {
	if m.state != nil {
		return m.state, nil
	}
	return nil, domain.ErrSetupNotFound
}

func (m *mockSetupRepo) ReplaceState(_ context.Context, s *domain.SetupState) error {
	m.state = s
	return nil
}

func (m *mockSetupRepo) Complete(ctx context.Context, s *domain.SetupState, tenant *domain.Tenant, admin *domain.User) error {
	if err := m.tenants.Create(ctx, tenant); err != nil {
		return err
	}
	if err := m.users.Create(ctx, admin); err != nil {
		return err
	}
	m.state = s
	m.state.IsComplete = true
	return nil
}
