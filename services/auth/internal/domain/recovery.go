package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

var ErrRecoveryUnavailable = apperrors.New("RECOVERY_UNAVAILABLE", "Passwort-Wiederherstellung vorübergehend nicht verfügbar. Bitte später erneut versuchen.", 503)

// RecoveryJob contains ciphertext only. Plain recovery credentials are never
// persisted or included in loggable repository errors.
type RecoveryJob struct {
	ID         uuid.UUID
	TenantID   uuid.UUID
	UserID     uuid.UUID
	TokenID    uuid.UUID
	Ciphertext []byte
	ExpiresAt  time.Time
	Attempts   int
	LeaseID    uuid.UUID
}

// RecoveryRepository makes credential issuance/consumption atomic. Delivery
// claims are short leases; network operations always run outside transactions.
type RecoveryRepository interface {
	Enqueue(ctx context.Context, token *PasswordResetToken, job *RecoveryJob, cooldown time.Duration) (bool, error)
	Complete(ctx context.Context, tokenHash, passwordHash string) error
	ClaimDelivery(ctx context.Context, lease time.Duration) (*RecoveryJob, error)
	FinishDelivery(ctx context.Context, job *RecoveryJob, delivered bool, next time.Time, code string) error
}
