package domain

import (
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Fehler der Ablaufverwaltung. Sie tragen ihren HTTP-Status selbst, damit die
// Meldung unverändert beim Benutzer ankommt.
var (
	ErrDefinitionNotFound   = errors.Wrap(errors.ErrNotFound, "Ablauf-Definition nicht gefunden.")
	ErrInstanceNotFound     = errors.Wrap(errors.ErrNotFound, "Ablauf nicht gefunden.")
	ErrTemplateNotFound     = errors.Wrap(errors.ErrNotFound, "Vorlage nicht gefunden.")
	ErrMissingName          = errors.Wrap(errors.ErrBadRequest, "Bitte einen Namen mit höchstens 255 Zeichen angeben.")
	ErrInvalidSteps         = errors.Wrap(errors.ErrBadRequest, "Ein Ablauf braucht 1 bis 50 Schritte; jeder Schritt braucht einen Namen mit höchstens 200 Zeichen.")
	ErrTextTooLong          = errors.Wrap(errors.ErrBadRequest, "Eine Angabe ist zu lang.")
	ErrDefinitionInactive   = errors.Wrap(errors.ErrConflict, "Diese Definition ist deaktiviert und kann nicht gestartet werden.")
	ErrDefinitionEmpty      = errors.Wrap(errors.ErrConflict, "Diese Definition hat keine Schritte. Bitte zuerst bearbeiten.")
	ErrInvalidReference     = errors.Wrap(errors.ErrBadRequest, "Ein Ablauf kann nur einem Projekt oder einer freien Bezeichnung zugeordnet werden.")
	ErrProjectNotFound      = errors.New("PROJECT_NOT_FOUND", "Das gewählte Projekt wurde nicht gefunden.", http.StatusBadRequest)
	ErrRecipientNotFound    = errors.New("RECIPIENT_NOT_FOUND", "Ein gewählter Empfänger existiert nicht oder ist deaktiviert.", http.StatusBadRequest)
	ErrReferenceUnavailable = errors.New("REFERENCE_UNAVAILABLE", "Projekt oder Empfänger konnten gerade nicht geprüft werden. Es wurde nichts gespeichert; bitte erneut versuchen.", http.StatusServiceUnavailable)
	ErrInvalidAction        = errors.Wrap(errors.ErrBadRequest, "Unbekannte Aktion.")
	ErrInvalidStatus        = errors.Wrap(errors.ErrBadRequest, "Ungültiger Status.")
	ErrInstanceClosed       = errors.New("INSTANCE_CLOSED", "Dieser Ablauf ist bereits beendet.", http.StatusConflict)
	ErrNothingToReopen      = errors.New("NOTHING_TO_REOPEN", "Es gibt keinen erledigten Schritt, der wieder geöffnet werden kann.", http.StatusConflict)
	ErrNotAssigned          = errors.Wrap(errors.ErrForbidden, "Diesen Schritt dürfen nur die zuständige Person sowie Admin und Manager abhaken.")
	ErrNoRecipient          = errors.New("NO_RECIPIENT", "Für den aktuellen Schritt ist kein Empfänger hinterlegt.", http.StatusConflict)
	ErrRevisionConflict     = errors.New("REVISION_CONFLICT", "Der Ablauf wurde zwischenzeitlich geändert. Bitte neu laden und erneut prüfen.", http.StatusConflict)
)
