package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock
// ---------------------------------------------------------------------------

type mockSessionRepo struct {
	createFn    func(ctx context.Context, s *domain.ScanSession) error
	getByIDFn   func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ScanSession, error)
	endFn       func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	updateSigFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, sig string) error
	incrementFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	getEventsFn func(ctx context.Context, sessionID uuid.UUID, tenantID uuid.UUID) ([]*domain.ScanEvent, error)
}

func (m *mockSessionRepo) Create(ctx context.Context, s *domain.ScanSession) error {
	if m.createFn != nil {
		return m.createFn(ctx, s)
	}
	return nil
}
func (m *mockSessionRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ScanSession, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ScanSession{ID: id, TenantID: tenantID, Status: domain.SessionStatusActive}, nil
}
func (m *mockSessionRepo) End(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	if m.endFn != nil {
		return m.endFn(ctx, id, tenantID)
	}
	return nil
}
func (m *mockSessionRepo) UpdateSignature(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, sig string) error {
	if m.updateSigFn != nil {
		return m.updateSigFn(ctx, id, tenantID, sig)
	}
	return nil
}
func (m *mockSessionRepo) IncrementItems(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	if m.incrementFn != nil {
		return m.incrementFn(ctx, id, tenantID)
	}
	return nil
}
func (m *mockSessionRepo) GetSessionEvents(ctx context.Context, sessionID uuid.UUID, tenantID uuid.UUID) ([]*domain.ScanEvent, error) {
	if m.getEventsFn != nil {
		return m.getEventsFn(ctx, sessionID, tenantID)
	}
	return nil, nil
}

func newTestSessionService(sr *mockSessionRepo) *SessionService {
	return NewSessionService(sr, zerolog.Nop(), "")
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestSessionService_Create_DefaultType(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	sess, err := svc.CreateSession(scanCtx, scanTenantID, scanUserID, CreateSessionRequest{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if sess.SessionType != domain.SessionTypeCheckout {
		t.Errorf("expected default type %q, got %q", domain.SessionTypeCheckout, sess.SessionType)
	}
	if sess.Status != domain.SessionStatusActive {
		t.Errorf("expected status %q, got %q", domain.SessionStatusActive, sess.Status)
	}
}

func TestSessionService_Create_InvalidType(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	_, err := svc.CreateSession(scanCtx, scanTenantID, scanUserID, CreateSessionRequest{SessionType: "nonsense"})
	if !errors.Is(err, domain.ErrInvalidSessionType) {
		t.Fatalf("expected ErrInvalidSessionType, got %v", err)
	}
}

func TestSessionService_Create_InventoryType(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	sess, err := svc.CreateSession(scanCtx, scanTenantID, scanUserID, CreateSessionRequest{SessionType: domain.SessionTypeInventory})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if sess.SessionType != domain.SessionTypeInventory {
		t.Errorf("expected type %q, got %q", domain.SessionTypeInventory, sess.SessionType)
	}
}

func TestSessionService_EndSession_Success(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	sess, err := svc.EndSession(scanCtx, uuid.New(), scanTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if sess == nil {
		t.Fatal("expected session to be returned")
	}
}

func TestSessionService_EndSession_RepoError(t *testing.T) {
	repo := &mockSessionRepo{
		endFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID) error {
			return errors.New("db error")
		},
	}
	svc := newTestSessionService(repo)

	_, err := svc.EndSession(scanCtx, uuid.New(), scanTenantID)
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

func TestSessionService_SaveSignature_Empty(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	err := svc.SaveSignature(scanCtx, uuid.New(), scanTenantID, SignatureRequest{})
	if err == nil {
		t.Fatal("expected error for empty signature")
	}
}

func TestSessionService_SaveSignature_Success(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	var signature bytes.Buffer
	if err := png.Encode(&signature, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	err := svc.SaveSignature(scanCtx, uuid.New(), scanTenantID, SignatureRequest{SignatureData: base64.StdEncoding.EncodeToString(signature.Bytes())})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestSessionService_GetProtocol_Success(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	proto, err := svc.GetProtocol(scanCtx, uuid.New(), scanTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if proto.Session == nil {
		t.Fatal("expected session in protocol")
	}
}

func TestSessionService_Resolve_EmptyIdentifier(t *testing.T) {
	svc := newTestSessionService(&mockSessionRepo{})

	_, err := svc.Resolve(scanCtx, scanTenantID, "", "", "", nil)
	if err == nil {
		t.Fatal("expected error for empty identifier")
	}
}
