package domain

import apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"

func invalid(message string) *apperrors.AppError {
	return apperrors.Wrap(apperrors.ErrBadRequest, message)
}

func conflict(message string) *apperrors.AppError {
	return apperrors.Wrap(apperrors.ErrConflict, message)
}

// Sentinel errors for the transport domain. They carry HTTP status and a German
// message, so handlers never have to guess the meaning from an error text.
var (
	ErrVehicleNotFound = apperrors.Wrap(apperrors.ErrNotFound, "Fahrzeug nicht gefunden")
	ErrOrderNotFound   = apperrors.Wrap(apperrors.ErrNotFound, "Tour nicht gefunden")
	ErrItemNotFound    = apperrors.Wrap(apperrors.ErrNotFound, "Ladungsposition nicht gefunden")
	ErrCostNotFound    = apperrors.Wrap(apperrors.ErrNotFound, "Kostenposition nicht gefunden")
	ErrProofNotFound   = apperrors.Wrap(apperrors.ErrNotFound, "Zu dieser Tour gibt es keinen Liefernachweis")

	ErrMissingVehicleName   = invalid("Fahrzeugname ist erforderlich (höchstens 255 Zeichen)")
	ErrInvalidLicensePlate  = invalid("Das Kennzeichen darf höchstens 50 Zeichen haben")
	ErrInvalidVehicleType   = invalid("Ungültiger Fahrzeugtyp")
	ErrInvalidLicenseClass  = invalid("Ungültige Führerscheinklasse")
	ErrInvalidVehicleValue  = invalid("Nutzlast, Volumen, Lademaße und Kilometerstand müssen gültige, nicht negative Werte sein")
	ErrInvalidDate          = invalid("Ungültiges Datum (erwartet JJJJ-MM-TT)")
	ErrInvalidVehicleStatus = invalid("Ungültiger Fahrzeugstatus")

	ErrVehicleStatusUnchanged = conflict("Das Fahrzeug hat diesen Status bereits")
	ErrVehicleInUse           = conflict("Das Fahrzeug ist noch auf einer Tour unterwegs. Bitte diese Tour zuerst abschließen")
	ErrVehicleHasOpenTours    = conflict("Für das Fahrzeug sind noch Touren geplant. Bitte diese zuerst umplanen oder stornieren")
	ErrVehicleHasTours        = conflict("Zu diesem Fahrzeug gibt es Touren. Bitte das Fahrzeug stilllegen statt löschen")
	ErrVehicleRetired         = conflict("Das Fahrzeug ist stillgelegt")
	ErrVehicleInMaintenance   = conflict("Das Fahrzeug ist in der Werkstatt")
	ErrVehicleBooked          = conflict("Das Fahrzeug ist in diesem Zeitraum bereits für eine andere Tour eingeplant")

	ErrInvalidOrderType      = invalid("Ungültige Tourart")
	ErrInvalidStatus         = invalid("Ungültiger Tourstatus")
	ErrInvalidPeriod         = invalid("Abfahrt und Ankunft sind erforderlich, die Ankunft muss nach der Abfahrt liegen")
	ErrInvalidTransition     = conflict("Dieser Statuswechsel ist nicht möglich")
	ErrOrderAlreadyCompleted = conflict("Die Tour ist bereits abgeschlossen")
	ErrOrderLocked           = conflict("Tour und Ladung können nur bis zur Abfahrt geändert werden")
	ErrNoVehicleAssigned     = conflict("Der Tour ist noch kein Fahrzeug zugewiesen")
	ErrOverweight            = conflict("Die Ladung überschreitet die Nutzlast des Fahrzeugs")

	ErrInvalidMileage    = invalid("Kilometerstände dürfen nicht negativ sein, der Endstand darf nicht unter dem Startstand liegen")
	ErrMileageNotAllowed = conflict("Der Startstand ist ab der Abfahrt, der Endstand ab der Lieferung möglich")

	ErrInvalidDistance = invalid("Bitte Kilometer bis 20.000 und einen Preis je km bis 1.000 € angeben")
	ErrPriceCancelled  = conflict("Eine stornierte Tour wird nicht berechnet")

	ErrMissingEquipmentID = invalid("Bitte ein Gerät auswählen")
	ErrInvalidItem        = invalid("Menge, Gewicht und Volumen der Ladungsposition prüfen")
	ErrDuplicateItem      = conflict("Das Gerät ist bereits geladen. Bitte die Menge der vorhandenen Position ändern")

	ErrInvalidImport = invalid("Bitte zwischen 1 und 500 Geräte zur Übernahme angeben, jedes nur einmal")

	ErrMissingRecipient    = invalid("Bitte den Namen des Empfängers angeben (höchstens 255 Zeichen)")
	ErrInvalidDeliveryTime = invalid("Der Lieferzeitpunkt muss zwischen dem Vortag der Tour und jetzt liegen")
	ErrMissingSignature    = invalid("Die Unterschrift fehlt")
	ErrInvalidSignature    = invalid("Die Unterschrift ist kein gültiges PNG-Bild")
	ErrSignatureTooLarge   = invalid("Die Unterschrift ist zu groß (höchstens 512 KB und 4 Millionen Bildpunkte)")
	ErrProofMileage        = invalid("Kilometerstände nach der Lieferung bitte über die Korrektur ändern")
	ErrProofExists         = conflict("Der Liefernachweis ist bereits erfasst und kann nicht geändert werden")
	ErrProofNotAllowed     = conflict("Ein Liefernachweis ist erst nach der Abfahrt möglich")

	ErrCostTypeRequired = invalid("Bitte eine gültige Kostenart auswählen")
	ErrInvalidAmount    = invalid("Der Betrag muss größer als 0 sein")
	ErrInvalidNote      = invalid("Bitte eine Notiz mit höchstens 2000 Zeichen eingeben")
	ErrTextTooLong      = invalid("Adressen und Bemerkungen dürfen höchstens 2000 Zeichen haben")
)
