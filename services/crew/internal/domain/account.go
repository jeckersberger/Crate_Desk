package domain

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Fehler der Verknüpfung zwischen Crew-Mitglied und Benutzerkonto.
var (
	ErrAccountMemberNotFound = apperrors.Wrap(apperrors.ErrNotFound, "Das Crew-Mitglied wurde nicht gefunden.")
	ErrAccountNotFound       = apperrors.Wrap(apperrors.ErrBadRequest, "Das Benutzerkonto wurde in diesem Mandanten nicht gefunden.")
	ErrAccountInactive       = apperrors.Wrap(apperrors.ErrBadRequest, "Das Benutzerkonto ist deaktiviert und kann nicht verknüpft werden.")
	ErrAccountTaken          = apperrors.Wrap(apperrors.ErrConflict, "Dieses Benutzerkonto ist bereits mit einem anderen Crew-Mitglied verknüpft.")
	ErrAccountLinked         = apperrors.Wrap(apperrors.ErrConflict, "Bitte zuerst die Verknüpfung mit dem Benutzerkonto lösen.")
	ErrAccountNotLinked      = apperrors.Wrap(apperrors.ErrForbidden, "Dieses Benutzerkonto ist keinem Crew-Mitglied zugeordnet. Bitte an die Administration wenden.")
	ErrAccountsUnavailable   = apperrors.New("AUTH_UNAVAILABLE", "Das Benutzerkonto konnte nicht geprüft werden. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
)

// Actor ist der angemeldete Benutzer, der eine Änderung vornimmt.
type Actor struct {
	ID    uuid.UUID
	Email string
	Role  string
}

// ManagesCrew gilt für Rollen, die für alle Crew-Mitglieder handeln dürfen.
func (a Actor) ManagesCrew() bool { return a.Role == "admin" || a.Role == "manager" }

// AccountEvent hält fest, wer eine Verknüpfung wann und wie geändert hat.
type AccountEvent struct {
	ID           int64      `json:"id"`
	CrewMemberID uuid.UUID  `json:"crew_member_id"`
	OldUserID    *uuid.UUID `json:"old_user_id"`
	NewUserID    *uuid.UUID `json:"new_user_id"`
	ActorID      uuid.UUID  `json:"actor_id"`
	ActorEmail   string     `json:"actor_email"`
	CreatedAt    time.Time  `json:"created_at"`
}

// AccountDirectory prüft Benutzerkonten beim Auth-Dienst.
type AccountDirectory interface {
	// RequireActive gibt nil zurück, wenn das Konto im Mandanten existiert und aktiv ist.
	// authorization ist der Anmeldenachweis des Aufrufers.
	RequireActive(ctx context.Context, authorization string, tenantID, userID uuid.UUID) error
}

// AccountRepository speichert die Verknüpfung zusammen mit ihrem Protokolleintrag.
type AccountRepository interface {
	SetAccount(ctx context.Context, tenantID, memberID uuid.UUID, userID *uuid.UUID, actor Actor) (*CrewMember, error)
	ListAccountEvents(ctx context.Context, tenantID, memberID uuid.UUID) ([]*AccountEvent, error)
}
