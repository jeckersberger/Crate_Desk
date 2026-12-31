package domain

import (
	"net/http"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Fachliche Fehler mit Meldungen, die unverändert in der Oberfläche erscheinen.
var (
	ErrPolicyNotFound     = apperrors.Wrap(apperrors.ErrNotFound, "Police nicht gefunden")
	ErrClaimNotFound      = apperrors.Wrap(apperrors.ErrNotFound, "Schadensfall nicht gefunden")
	ErrInsuredNotFound    = apperrors.Wrap(apperrors.ErrNotFound, "Zuordnung nicht gefunden")
	ErrEquipmentNotFound  = apperrors.Wrap(apperrors.ErrNotFound, "Gerät nicht gefunden")
	ErrProjectNotFound    = apperrors.Wrap(apperrors.ErrNotFound, "Projekt nicht gefunden")
	ErrEquipmentInsured   = apperrors.Wrap(apperrors.ErrConflict, "Das Gerät ist dieser Police bereits zugeordnet")
	ErrClaimChanged       = apperrors.Wrap(apperrors.ErrConflict, "Der Schadensfall wurde inzwischen geändert. Bitte neu laden")
	ErrClaimFinished      = apperrors.Wrap(apperrors.ErrConflict, "Abgeschlossene Schadensfälle können nur noch um Notizen ergänzt werden")
	ErrReferenceUnchecked = apperrors.New("REFERENCE_UNAVAILABLE", "Gerät oder Projekt kann gerade nicht geprüft werden. Bitte später erneut versuchen", http.StatusServiceUnavailable)

	ErrInvalidStatusTransition = apperrors.Wrap(apperrors.ErrConflict, "Dieser Statuswechsel ist nicht erlaubt")
	ErrStatusRequired          = Invalid("Status ist erforderlich")
	ErrStatusViaTransition     = Invalid("Der Status kann nur über den Statuswechsel geändert werden")
)

// Invalid creates a validation error with a message for the user.
func Invalid(message string) error {
	return apperrors.Wrap(apperrors.ErrBadRequest, message)
}
