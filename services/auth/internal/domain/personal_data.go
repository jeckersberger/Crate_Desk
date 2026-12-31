package domain

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

var (
	ErrUserAnonymized = apperrors.New("ALREADY_ANONYMIZED", "Die Personendaten dieses Benutzers wurden entfernt. Das Konto kann nicht mehr geändert oder entsperrt werden.", http.StatusConflict)
	ErrUserActive     = apperrors.New("USER_ACTIVE", "Bitte das Konto zuerst sperren. Nur gesperrte Benutzer können anonymisiert werden.", http.StatusConflict)
	ErrSelfAnonymize  = apperrors.New("SELF_ANONYMIZATION", "Das eigene Konto kann nicht anonymisiert werden.", http.StatusBadRequest)
)

// UserDisclosure sind alle im Anmeldedienst gespeicherten Angaben zu einem Benutzer.
type UserDisclosure struct {
	User        *User                 `json:"user"`
	Sessions    []Session             `json:"sessions"`
	Invitations []DisclosedInvitation `json:"invitations"`
	TwoFactor   *time.Time            `json:"two_factor_since,omitempty"`
}

// DisclosedInvitation ist eine Einladung an die Adresse der Person.
type DisclosedInvitation struct {
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// UserPersonalDataRepository liest und entfernt die Personendaten eines Kontos.
type UserPersonalDataRepository interface {
	Disclose(ctx context.Context, user *User) (*UserDisclosure, error)
	// Anonymize meldet ErrUserActive oder ErrUserAnonymized, wenn der Zustand nicht passt.
	Anonymize(ctx context.Context, tenantID, userID uuid.UUID, passwordHash string) error
}

// PersonalDataService ist ein anderer Dienst, der Angaben zu Benutzern speichert.
type PersonalDataService interface {
	Preview(ctx context.Context, authorization string, subject personaldata.Subject) (personaldata.Overview, error)
	Anonymize(ctx context.Context, authorization string, subject personaldata.Subject) error
}
