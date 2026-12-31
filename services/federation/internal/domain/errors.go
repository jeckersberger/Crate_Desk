package domain

import (
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Fehler der Partner- und Zumietungsverwaltung. Sie tragen ihren HTTP-Status
// selbst, damit die Meldung unverändert beim Benutzer ankommt.
var (
	ErrPartnerNotFound      = errors.Wrap(errors.ErrNotFound, "Partnerfirma nicht gefunden.")
	ErrRequestNotFound      = errors.Wrap(errors.ErrNotFound, "Zumietung nicht gefunden.")
	ErrProjectNotFound      = errors.New("PROJECT_NOT_FOUND", "Das gewählte Projekt wurde nicht gefunden.", http.StatusBadRequest)
	ErrProjectUnavailable   = errors.New("PROJECT_UNAVAILABLE", "Das Projekt konnte gerade nicht geprüft werden. Es wurde nichts gespeichert; bitte erneut versuchen.", http.StatusServiceUnavailable)
	ErrMissingPartnerName   = errors.Wrap(errors.ErrBadRequest, "Bitte einen Firmennamen mit höchstens 255 Zeichen angeben.")
	ErrInvalidPartnerStatus = errors.Wrap(errors.ErrBadRequest, "Ungültiger Partnerstatus.")
	ErrInvalidPartnerEmail  = errors.Wrap(errors.ErrBadRequest, "Die E-Mail-Adresse ist ungültig.")
	ErrInvalidPartnerURL    = errors.Wrap(errors.ErrBadRequest, "Die Webseite muss mit http:// oder https:// beginnen.")
	ErrFieldTooLong         = errors.Wrap(errors.ErrBadRequest, "Eine Angabe ist zu lang.")
	ErrPartnerNotActive     = errors.Wrap(errors.ErrConflict, "Diese Partnerfirma ist inaktiv oder gesperrt. Bitte zuerst aktivieren.")
	ErrMissingItem          = errors.Wrap(errors.ErrBadRequest, "Bitte angeben, was zugemietet wird (höchstens 500 Zeichen).")
	ErrInvalidQuantity      = errors.Wrap(errors.ErrBadRequest, "Die Menge muss zwischen 1 und 1.000.000 liegen.")
	ErrInvalidPeriod        = errors.Wrap(errors.ErrBadRequest, "Bitte einen gültigen Zeitraum angeben; das Ende darf nicht vor dem Beginn liegen.")
	ErrInvalidPrice         = errors.Wrap(errors.ErrBadRequest, "Der Preis darf nicht negativ sein.")
	ErrPriceRequired        = errors.Wrap(errors.ErrConflict, "Bitte vor der Bestätigung den vereinbarten Preis eintragen.")
	ErrInvalidRequestStatus = errors.Wrap(errors.ErrBadRequest, "Ungültiger Zumietungsstatus.")
	ErrInvalidTransition    = errors.New("INVALID_STATUS_TRANSITION", "Dieser Statuswechsel ist nicht möglich.", http.StatusConflict)
	ErrRequestClosed        = errors.Wrap(errors.ErrConflict, "Eine abgeschlossene Zumietung kann nicht mehr geändert werden.")
	ErrRevisionConflict     = errors.New("REVISION_CONFLICT", "Die Zumietung wurde zwischenzeitlich geändert. Bitte neu laden und erneut prüfen.", http.StatusConflict)
)
