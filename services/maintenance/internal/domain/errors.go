package domain

import (
	"net/http"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func invalid(message string) error  { return apperrors.Wrap(apperrors.ErrBadRequest, message) }
func conflict(message string) error { return apperrors.Wrap(apperrors.ErrConflict, message) }
func missing(message string) error  { return apperrors.Wrap(apperrors.ErrNotFound, message) }
func unavailable(message string) error {
	return apperrors.New("SERVICE_UNAVAILABLE", message, http.StatusServiceUnavailable)
}

// HoldRejected gibt die Begründung weiter, mit der das Inventar eine Sperre ablehnt.
func HoldRejected(message string) error {
	if message == "" {
		message = "Das Inventar hat die Verleihsperre abgelehnt"
	}
	return conflict(message)
}

// Fachliche Fehler. Sie tragen Statuscode und deutschen Text für die Oberfläche.
var (
	ErrScheduleNotFound = missing("Wartungsplan nicht gefunden")
	ErrTaskNotFound     = missing("Aufgabe nicht gefunden")

	ErrEquipmentRequired = invalid("Bitte ein Gerät angeben")
	ErrInvalidPeriod     = invalid("Bitte einen gültigen Zeitraum angeben")
	ErrNameRequired      = invalid("Name ist erforderlich")
	ErrTitleRequired     = invalid("Titel ist erforderlich")
	ErrTextTooLong       = invalid("Name oder Titel darf höchstens 255 Zeichen haben")
	ErrInvalidDate       = invalid("Ungültiges Datum, erwartet wird JJJJ-MM-TT")
	ErrInvalidPriority   = invalid("Ungültige Priorität")
	ErrInvalidStatus     = invalid("Ungültiger Aufgabenstatus")
	ErrInvalidTaskType   = invalid("Ungültige Aufgabenart")
	ErrInvalidCost       = invalid("Kosten dürfen nicht negativ sein")
	ErrInvalidChecklist  = invalid("Die Checkliste darf höchstens 100 Punkte mit je 1 bis 500 Zeichen enthalten")
	ErrInvalidInterval   = invalid("Das Intervall muss zwischen 1 und 3650 Tagen liegen")
	ErrDueDateRequired   = invalid("Ein aktiver Wartungsplan braucht eine nächste Fälligkeit")
	ErrScheduleMismatch  = invalid("Der Wartungsplan gehört nicht zu diesem Gerät")
	ErrOpenChecklist     = invalid("Es sind noch Prüfpunkte offen. Bitte abhaken oder in der Abschlussnotiz begründen")

	ErrTaskAlreadyCompleted = conflict("Die Aufgabe ist bereits abgeschlossen")
	ErrTaskClosed           = conflict("Abgeschlossene oder abgebrochene Aufgaben können nicht bearbeitet werden")
	ErrInvalidTransition    = conflict("Dieser Statuswechsel ist nicht möglich")
	ErrUseComplete          = conflict("Aufgaben bitte über „Abschließen“ beenden")
	ErrStale                = conflict("Der Eintrag wurde inzwischen geändert. Bitte neu laden und erneut versuchen")
	ErrOccurrenceOpen       = conflict("Für diesen Wartungsplan ist bereits eine Aufgabe offen")

	ErrCheckDateRequired    = invalid("Prüfdatum ist erforderlich")
	ErrCheckDateFuture      = invalid("Das Prüfdatum darf nicht in der Zukunft liegen")
	ErrNextCheckDate        = invalid("Der nächste Prüftermin muss nach dem Prüfdatum liegen")
	ErrInvalidMeasurement   = invalid("Messwerte müssen zwischen 0 und 999999 liegen")
	ErrInvalidTestStandard  = invalid("Ungültige Prüfnorm")
	ErrInvalidResult        = invalid("Ungültiges Prüfergebnis")
	ErrInspectorRequired    = invalid("Bitte den Namen des Prüfers angeben")
	ErrInspectionsRequired  = invalid("Bitte Sicht- und Funktionsprüfung angeben")
	ErrResultTooLenient     = invalid("Sichtprüfung, Funktionsprüfung oder ein Messwert ist nicht in Ordnung. Das Ergebnis muss „Nicht bestanden“ lauten")
	ErrMeasurementMissing   = invalid("Ohne Messwert ist höchstens „Bedingt bestanden“ möglich")
	ErrConditionRequired    = invalid("Bei „Bedingt bestanden“ bitte die Auflagen in den Bemerkungen nennen")
	ErrInvalidLimit         = invalid("Der abweichende Schutzleiter-Grenzwert muss größer als 0 und höchstens 1 Ohm sein")
	ErrInventoryUnavailable = unavailable("Das Inventar ist gerade nicht erreichbar. Es wurde nichts gespeichert. Bitte gleich noch einmal versuchen")
	ErrCrewUnavailable      = unavailable("Die Crew-Verwaltung ist gerade nicht erreichbar. Es wurde nichts gespeichert. Bitte gleich noch einmal versuchen")
	ErrSaveAfterHold        = unavailable("Speichern fehlgeschlagen. Das Gerät ist zur Sicherheit bereits für den Verleih gesperrt. Bitte erneut speichern")
	ErrHoldsUnknown         = unavailable("Das Inventar ist gerade nicht erreichbar. Ob das Gerät gesperrt ist, ist deshalb nicht bekannt")
	ErrReleaseFailed        = unavailable("Das Inventar ist gerade nicht erreichbar. Die Verleihsperre bleibt bestehen. Bitte gleich noch einmal versuchen")
	ErrEquipmentNotFound    = invalid("Das Gerät wurde im Inventar nicht gefunden")
	ErrCrewNotFound         = invalid("Die zugewiesene Person wurde nicht gefunden")
	ErrHoldQuantity         = invalid("Die gesperrte Menge muss zwischen 1 und dem Gesamtbestand liegen")
	ErrHoldNotFound         = missing("Vorgang zur Verleihsperre nicht gefunden")
	ErrHoldNeeded           = conflict("Die Sperre bleibt bestehen, bis die Reparatur beendet oder ein neuer E-Check gespeichert ist")
	ErrHoldNotNeeded        = conflict("Für diesen Vorgang ist keine Verleihsperre mehr nötig")
	ErrHoldActive           = conflict("Zuerst die Aufgabe beenden und die Verleihsperre aufheben")
	ErrAlreadySaved         = conflict("Dieser Vorgang wurde bereits mit anderen Angaben gespeichert. Bitte neu laden")

	ErrImportSize = invalid("Bitte zwischen 1 und 25 Prüfungen auf einmal senden")

	ErrLimitReasonRequired = invalid("Bitte den abweichenden Schutzleiter-Grenzwert begründen, zum Beispiel mit der Leitungslänge")
)
