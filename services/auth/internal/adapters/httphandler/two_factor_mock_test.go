package httphandler_test

import (
	"context"
	"encoding/base64"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type mockTwoFactor struct {
	tenant   uuid.UUID
	secret   []byte
	enabled  *time.Time
	lastStep int64
	attempts int
	codes    map[string]bool // Prüfsumme -> verbraucht
}

type mockChallenge struct {
	domain.TwoFactorChallenge
	attempts int
	used     bool
}

// mockTwoFactorRepo verhält sich wie die Datenbank; deren Verhalten prüfen eigene Tests.
type mockTwoFactorRepo struct {
	mu         sync.Mutex
	users      *mockUserRepo
	sessions   *mockSessionRepo
	qr         *mockQRLoginRepo
	service    *application.TwoFactorService
	rows       map[uuid.UUID]*mockTwoFactor
	challenges map[string]*mockChallenge
	mandatory  map[uuid.UUID]bool
}

func configureTestTwoFactor(auth *application.AuthService, users *mockUserRepo, sessions *mockSessionRepo, qr *mockQRLoginRepo, log zerolog.Logger) *mockTwoFactorRepo {
	codec, err := maildelivery.NewCodec(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		panic(err)
	}
	repo := &mockTwoFactorRepo{users: users, sessions: sessions, qr: qr, rows: map[uuid.UUID]*mockTwoFactor{}, challenges: map[string]*mockChallenge{}, mandatory: map[uuid.UUID]bool{}}
	repo.service = application.NewTwoFactorService(repo, codec, log)
	auth.SetTwoFactor(repo.service)
	return repo
}

func (m *mockTwoFactorRepo) row(tenantID, userID uuid.UUID, enabled bool) *mockTwoFactor {
	if row := m.rows[userID]; row != nil && row.tenant == tenantID && (row.enabled != nil) == enabled {
		return row
	}
	return nil
}

func (m *mockTwoFactorRepo) State(_ context.Context, tenantID, userID uuid.UUID) (domain.TwoFactorState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := domain.TwoFactorState{Mandatory: m.mandatory[tenantID]}
	if row := m.row(tenantID, userID, true); row != nil {
		state.Enabled, state.EnabledAt = true, row.enabled
		for _, used := range row.codes {
			if !used {
				state.RecoveryCodes++
			}
		}
	}
	return state, nil
}

func (m *mockTwoFactorRepo) SavePending(_ context.Context, tenantID, userID uuid.UUID, secret []byte) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.row(tenantID, userID, true) != nil {
		return false, nil
	}
	m.rows[userID] = &mockTwoFactor{tenant: tenantID, secret: secret}
	return true, nil
}

func (m *mockTwoFactorRepo) Secret(_ context.Context, tenantID, userID uuid.UUID, enabled bool) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row := m.row(tenantID, userID, enabled); row != nil {
		return row.secret, nil
	}
	return nil, nil
}

func (m *mockTwoFactorRepo) endOthers(userID, keep uuid.UUID) {
	_, _ = m.sessions.DeactivateOthers(context.Background(), userID, keep)
	for _, token := range m.qr.tokens {
		if token.UserID == userID {
			token.Used = true
		}
	}
	for hash, challenge := range m.challenges {
		if challenge.UserID == userID {
			delete(m.challenges, hash)
		}
	}
}

func (m *mockTwoFactorRepo) Enable(_ context.Context, tenantID, userID uuid.UUID, secret []byte, step int64, codes []string, keep uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row := m.row(tenantID, userID, false)
	if row == nil || string(row.secret) != string(secret) {
		return false, nil
	}
	now := time.Now()
	row.enabled, row.lastStep = &now, step
	row.setCodes(codes)
	if session := m.sessions.sessions[keep]; session != nil {
		session.SecondFactor = true
	}
	m.endOthers(userID, keep)
	return true, nil
}

func (t *mockTwoFactor) setCodes(codes []string) {
	t.codes = map[string]bool{}
	for _, code := range codes {
		t.codes[code] = false
	}
}

func (m *mockTwoFactorRepo) Remove(_ context.Context, tenantID, userID, keep uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.row(tenantID, userID, true) == nil {
		return false, nil
	}
	delete(m.rows, userID)
	m.endOthers(userID, keep)
	return true, nil
}

func (m *mockTwoFactorRepo) ReplaceCodes(_ context.Context, tenantID, userID uuid.UUID, codes []string, keep uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	row := m.row(tenantID, userID, true)
	if row == nil {
		return domain.ErrTwoFactorInactive
	}
	row.setCodes(codes)
	m.endOthers(userID, keep)
	return nil
}

func (m *mockTwoFactorRepo) ReserveAttempt(_ context.Context, userID uuid.UUID, limit int, _ time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row := m.rows[userID]; row != nil && row.attempts < limit {
		row.attempts++
		return true, nil
	}
	return false, nil
}

func (m *mockTwoFactorRepo) ResetAttempts(_ context.Context, userID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row := m.rows[userID]; row != nil {
		row.attempts = 0
	}
	return nil
}

func (m *mockTwoFactorRepo) ConsumeStep(_ context.Context, tenantID, userID uuid.UUID, step int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row := m.row(tenantID, userID, true)
	if row == nil || row.lastStep >= step {
		return false, nil
	}
	row.lastStep = step
	return true, nil
}

func (m *mockTwoFactorRepo) ConsumeRecoveryCode(_ context.Context, tenantID, userID uuid.UUID, hash string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row := m.row(tenantID, userID, true)
	if row == nil {
		return false, nil
	}
	if used, ok := row.codes[hash]; !ok || used {
		return false, nil
	}
	row.codes[hash] = true
	return true, nil
}

func (m *mockTwoFactorRepo) CreateChallenge(_ context.Context, c *domain.TwoFactorChallenge, _ int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.challenges[c.TokenHash] = &mockChallenge{TwoFactorChallenge: *c}
	return nil
}

func (m *mockTwoFactorRepo) GetChallenge(_ context.Context, hash string) (*domain.TwoFactorChallenge, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.challenges[hash]
	if c == nil || c.used || c.attempts >= c.MaxAttempts || time.Now().After(c.ExpiresAt) {
		return nil, domain.ErrTwoFactorExpired
	}
	return &c.TwoFactorChallenge, nil
}

func (m *mockTwoFactorRepo) ClaimChallenge(ctx context.Context, hash string) (*domain.TwoFactorChallenge, error) {
	c, err := m.GetChallenge(ctx, hash)
	if err == nil {
		m.mu.Lock()
		m.challenges[hash].attempts++
		m.mu.Unlock()
	}
	return c, err
}

func (m *mockTwoFactorRepo) FinishChallenge(_ context.Context, id uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.challenges {
		if c.ID == id && !c.used {
			c.used = true
			return true, nil
		}
	}
	return false, nil
}

func (m *mockTwoFactorRepo) Mandatory(_ context.Context, tenantID uuid.UUID) (bool, error) {
	return m.mandatory[tenantID], nil
}

func (m *mockTwoFactorRepo) SetMandatory(_ context.Context, tenantID uuid.UUID, mandatory bool) error {
	m.mandatory[tenantID] = mandatory
	return nil
}

func (m *mockTwoFactorRepo) EnabledUsers(_ context.Context, tenantID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for id, row := range m.rows {
		if row.tenant == tenantID && row.enabled != nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
