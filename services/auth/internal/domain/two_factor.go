package domain

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

var (
	ErrTwoFactorCode = apperrors.New("TWO_FACTOR_CODE_WRONG",
		"Der Code stimmt nicht oder wurde schon benutzt. Bitte den nächsten Code aus der App eingeben.", http.StatusBadRequest)
	ErrTwoFactorPaused = apperrors.New("TWO_FACTOR_PAUSED",
		"Zu viele falsche Codes. Bitte einen Wiederherstellungscode verwenden oder es morgen erneut versuchen.", http.StatusForbidden)
	ErrTwoFactorExpired = apperrors.New("TWO_FACTOR_EXPIRED",
		"Die Anmeldung ist abgelaufen. Bitte noch einmal mit dem Passwort beginnen.", http.StatusUnauthorized)
	ErrTwoFactorActive = apperrors.New("TWO_FACTOR_ACTIVE",
		"Die Anmeldung in zwei Schritten ist schon eingeschaltet.", http.StatusConflict)
	ErrTwoFactorInactive = apperrors.New("TWO_FACTOR_INACTIVE",
		"Die Anmeldung in zwei Schritten ist nicht eingeschaltet.", http.StatusConflict)
	ErrTwoFactorNoSetup = apperrors.New("TWO_FACTOR_NO_SETUP",
		"Die Einrichtung ist abgelaufen. Bitte neu beginnen und den neuen QR-Code scannen.", http.StatusConflict)
	ErrTwoFactorMandatory = apperrors.New("TWO_FACTOR_MANDATORY",
		"Ihre Firma schreibt die Anmeldung in zwei Schritten vor. Sie lässt sich nicht ausschalten.", http.StatusConflict)
	ErrTwoFactorUnavailable = apperrors.New("TWO_FACTOR_UNAVAILABLE",
		"Codes aus der App lassen sich gerade nicht prüfen. Bitte einen Wiederherstellungscode verwenden oder den Administrator fragen.", http.StatusServiceUnavailable)
	ErrTwoFactorSelfReset = apperrors.New("TWO_FACTOR_SELF_RESET",
		"Das eigene Konto lässt sich nur im Profil ändern.", http.StatusBadRequest)

	// Für Programme ohne zweiten Schritt, also die Scanner-App: Sie zeigt den Text unverändert an.
	ErrTwoFactorUseQR = apperrors.New("TWO_FACTOR_USE_QR",
		"Dieses Konto ist durch die Anmeldung in zwei Schritten geschützt. Bitte per QR-Code anmelden: im Browser das eigene Profil öffnen und „Scanner per QR-Code anmelden“ wählen.", http.StatusForbidden)
	ErrTwoFactorSetupInBrowser = apperrors.New("TWO_FACTOR_SETUP_IN_BROWSER",
		"Ihre Firma schreibt die Anmeldung in zwei Schritten vor. Bitte melden Sie sich zuerst im Browser an und richten Sie sie dort ein. Danach per QR-Code anmelden.", http.StatusForbidden)
	ErrTwoFactorSetupFirst = apperrors.New("TWO_FACTOR_SETUP_FIRST",
		"Ihre Firma schreibt die Anmeldung in zwei Schritten vor. Bitte zuerst im Profil einschalten.", http.StatusForbidden)
	ErrTwoFactorOwnQR = apperrors.New("TWO_FACTOR_OWN_QR",
		"Diese Person nutzt die Anmeldung in zwei Schritten und muss den QR-Code im eigenen Profil erzeugen.", http.StatusForbidden)
)

// TwoFactorState beschreibt, was für ein Konto gilt.
type TwoFactorState struct {
	Enabled   bool
	EnabledAt *time.Time
	// Mandatory: Die Firma schreibt den zweiten Schritt für die Rolle vor.
	Mandatory     bool
	RecoveryCodes int
}

// Zweck einer Zwischenkennung nach richtigem Passwort.
const (
	ChallengeVerify = "verify"
	ChallengeSetup  = "setup"
)

// TwoFactorChallenge ist der Stand einer Anmeldung zwischen Passwort und Code.
type TwoFactorChallenge struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	UserID        uuid.UUID
	TokenHash     string
	Purpose       string
	CredentialRef string
	MaxAttempts   int
	ExpiresAt     time.Time
}

// TwoFactorRepository speichert den zweiten Schritt. Alles, was nur einmal gelten darf,
// wird mit einer einzigen Anweisung verbraucht, damit parallele Versuche nicht beide gelingen.
type TwoFactorRepository interface {
	State(ctx context.Context, tenantID, userID uuid.UUID) (TwoFactorState, error)
	// SavePending ersetzt eine noch nicht bestätigte Einrichtung und meldet false, wenn sie schon aktiv ist.
	SavePending(ctx context.Context, tenantID, userID uuid.UUID, secret []byte) (bool, error)
	// Secret liefert den verschlüsselten Schlüssel; nil, wenn es keinen in diesem Zustand gibt.
	Secret(ctx context.Context, tenantID, userID uuid.UUID, enabled bool) ([]byte, error)
	// Enable schaltet genau diesen Schlüssel scharf, speichert die Codes und beendet alle
	// Sitzungen außer keep. false: Die Einrichtung wurde ersetzt oder ist abgelaufen.
	Enable(ctx context.Context, tenantID, userID uuid.UUID, secret []byte, step int64, codes []string, keep uuid.UUID) (bool, error)
	// Remove löscht den zweiten Schritt und beendet alle Sitzungen außer keep.
	Remove(ctx context.Context, tenantID, userID, keep uuid.UUID) (bool, error)
	// ReplaceCodes ersetzt die Wiederherstellungscodes und beendet alle Sitzungen außer keep.
	ReplaceCodes(ctx context.Context, tenantID, userID uuid.UUID, codes []string, keep uuid.UUID) error

	// ReserveAttempt zählt einen Versuch, bevor geprüft wird. false: Das Kontingent ist aufgebraucht.
	ReserveAttempt(ctx context.Context, userID uuid.UUID, limit int, window time.Duration) (bool, error)
	ResetAttempts(ctx context.Context, userID uuid.UUID) error
	ConsumeStep(ctx context.Context, tenantID, userID uuid.UUID, step int64) (bool, error)
	ConsumeRecoveryCode(ctx context.Context, tenantID, userID uuid.UUID, codeHash string) (bool, error)

	// CreateChallenge hält höchstens open Anmeldungen je Konto offen.
	CreateChallenge(ctx context.Context, challenge *TwoFactorChallenge, open int) error
	GetChallenge(ctx context.Context, tokenHash string) (*TwoFactorChallenge, error)
	// ClaimChallenge verbraucht einen Versuch der Zwischenkennung.
	ClaimChallenge(ctx context.Context, tokenHash string) (*TwoFactorChallenge, error)
	FinishChallenge(ctx context.Context, id uuid.UUID) (bool, error)

	Mandatory(ctx context.Context, tenantID uuid.UUID) (bool, error)
	SetMandatory(ctx context.Context, tenantID uuid.UUID, mandatory bool) error
	EnabledUsers(ctx context.Context, tenantID uuid.UUID) ([]uuid.UUID, error)
}

// TwoFactorRole meldet, für welche Rollen eine Firma den zweiten Schritt vorschreiben kann.
func TwoFactorRole(role string) bool { return role == RoleAdmin || role == RoleManager }
