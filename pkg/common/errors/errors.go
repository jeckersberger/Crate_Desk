package errors

import (
	stderrors "errors"
	"fmt"
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

// AppError represents a structured application error with an HTTP status code.
type AppError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"-"`
	Details    any    `json:"-"` // optional structured cause for the interface
}

// Error implements the error interface.
func (e *AppError) Error() string {
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

// New creates a new AppError with the given fields.
func New(code, message string, httpStatus int) *AppError {
	return &AppError{
		Code:       code,
		Message:    message,
		HTTPStatus: httpStatus,
	}
}

// Common pre-defined application errors.
var (
	ErrNotFound     = New("NOT_FOUND", "Der Eintrag wurde nicht gefunden.", http.StatusNotFound)
	ErrUnauthorized = New("UNAUTHORIZED", "Bitte melden Sie sich an.", http.StatusUnauthorized)
	ErrForbidden    = New("FORBIDDEN", "Für diese Aktion fehlt Ihnen die Berechtigung.", http.StatusForbidden)
	ErrBadRequest   = New("BAD_REQUEST", "Die Anfrage ist ungültig. Bitte die Eingaben prüfen.", http.StatusBadRequest)
	ErrConflict     = New("CONFLICT", "Der Eintrag existiert bereits oder wurde zwischenzeitlich geändert. Bitte neu laden.", http.StatusConflict)
	ErrInternal     = New("INTERNAL_ERROR", "Es ist ein interner Fehler aufgetreten. Bitte später erneut versuchen.", http.StatusInternalServerError)
)

// Wrap creates a copy of a base AppError with a custom message.
func Wrap(base *AppError, message string) *AppError {
	return &AppError{
		Code:       base.Code,
		Message:    message,
		HTTPStatus: base.HTTPStatus,
	}
}

// HandleError inspects the error and writes the appropriate JSON response.
// If the error (or any wrapped cause) is an *AppError, its code/message/status
// are used. Otherwise it checks for known domain error patterns and falls back
// to a generic 500.
func HandleError(w http.ResponseWriter, err error) {
	var appErr *AppError
	if stderrors.As(err, &appErr) {
		response.ErrorWithDetails(w, appErr.HTTPStatus, appErr.Code, appErr.Message, appErr.Details)
		return
	}

	// Map well-known domain errors to HTTP status codes.
	if mapped, ok := mapDomainError(err); ok {
		response.Error(w, mapped.HTTPStatus, mapped.Code, mapped.Message)
		return
	}

	response.Error(w, http.StatusInternalServerError, ErrInternal.Code, ErrInternal.Message)
}

// domainErrorMappings maps error message substrings to AppErrors.
var domainErrorMappings = []struct {
	substr string
	appErr *AppError
}{
	{"not found", ErrNotFound},
	{"invalid equipment status", Wrap(ErrBadRequest, "Ungültiger Equipment-Status")},
	{"invalid equipment condition", Wrap(ErrBadRequest, "Ungültiger Equipment-Zustand")},
	{"has child categories", Wrap(ErrConflict, "Kategorie hat Unterkategorien")},
	{"has associated equipment", Wrap(ErrConflict, "Kategorie hat zugeordnetes Equipment")},
	{"duplicate barcode", Wrap(ErrConflict, "Barcode bereits vergeben")},
	{"duplicate rfid", Wrap(ErrConflict, "RFID-Tag bereits vergeben")},
	{"not available", Wrap(ErrConflict, "Equipment ist nicht verfügbar")},
	{"invalid project status", Wrap(ErrBadRequest, "Ungültiger Projekt-Status")},
	{"invalid project equipment status", Wrap(ErrBadRequest, "Ungültiger Projekt-Equipment-Status")},
	{"invalid packlist item status", Wrap(ErrBadRequest, "Ungültiger Packlist-Item-Status")},
	{"invalid item status transition", Wrap(ErrBadRequest, "Ungültiger Status-Übergang für Packlist-Item")},
	{"packlist item not found", ErrNotFound},
	{"reservation conflict", Wrap(ErrConflict, "Reservierungskonflikt")},
	{"project has assigned equipment", Wrap(ErrConflict, "Projekt hat zugeordnetes Equipment")},
	{"name is required", Wrap(ErrBadRequest, "Name ist erforderlich")},
	{"end_date must be after start_date", Wrap(ErrBadRequest, "Enddatum muss nach Startdatum liegen")},
	{"invalid start_date", Wrap(ErrBadRequest, "Ungültiges Startdatum")},
	{"invalid end_date", Wrap(ErrBadRequest, "Ungültiges Enddatum")},
	{"company name is required", Wrap(ErrBadRequest, "Firmenname ist erforderlich")},
	{"first_name and last_name are required", Wrap(ErrBadRequest, "Vor- und Nachname sind erforderlich")},
	{"note content is required", Wrap(ErrBadRequest, "Notizinhalt ist erforderlich")},
	{"invoice is not in draft status", Wrap(ErrBadRequest, "Rechnung ist nicht im Entwurfsstatus")},
	{"invoice is already fully paid", Wrap(ErrBadRequest, "Rechnung ist bereits vollständig bezahlt")},
	{"invalid invoice type", Wrap(ErrBadRequest, "Ungültiger Rechnungstyp")},
	{"payment exceeds remaining balance", Wrap(ErrBadRequest, "Zahlung übersteigt den offenen Betrag")},
	{"customer_name is required", Wrap(ErrBadRequest, "Kundenname ist erforderlich")},
	{"description is required", Wrap(ErrBadRequest, "Beschreibung ist erforderlich")},
	{"amount must be positive", Wrap(ErrBadRequest, "Betrag muss positiv sein")},
	{"invoice cannot accept payments", Wrap(ErrBadRequest, "Rechnung kann keine Zahlungen empfangen")},
	// Scanner domain errors
	{"invalid scan action", Wrap(ErrBadRequest, "Ungültige Scan-Aktion")},
	{"scan event not found", ErrNotFound},
	{"scanner device not found", ErrNotFound},
	{"duplicate device", Wrap(ErrConflict, "Scanner-Gerät bereits registriert")},
	{"barcode or rfid_tag is required", Wrap(ErrBadRequest, "Barcode oder RFID-Tag erforderlich")},
	{"equipment_id is required for checkout", Wrap(ErrBadRequest, "Equipment-ID für Check-Out erforderlich")},
	{"project_id is required for checkout", Wrap(ErrBadRequest, "Projekt-ID für Check-Out erforderlich")},
	{"scan session not found", ErrNotFound},
	{"scan session already completed", Wrap(ErrConflict, "Scan-Session bereits abgeschlossen")},
	{"invalid session type", Wrap(ErrBadRequest, "Ungültiger Session-Typ")},
	{"signature_data is required", Wrap(ErrBadRequest, "Signatur-Daten erforderlich")},
	{"identifier is required", Wrap(ErrBadRequest, "Identifier ist erforderlich")},
	// Warehouse domain errors
	{"warehouse not found", ErrNotFound},
	{"zone not found", ErrNotFound},
	{"rack not found", ErrNotFound},
	{"location not found", ErrNotFound},
	{"movement not found", ErrNotFound},
	{"inventory check not found", ErrNotFound},
	{"inventory check already completed", Wrap(ErrConflict, "Inventur bereits abgeschlossen")},
	{"duplicate location code", Wrap(ErrConflict, "Diese Platzbezeichnung gibt es schon. Sie muss in der ganzen Firma eindeutig sein, damit der Scanner den Platz erkennt – bei mehreren Lagern hilft ein Kürzel davor, zum Beispiel AL-A-01")},
	{"warehouse name is required", Wrap(ErrBadRequest, "Lagername ist erforderlich")},
	{"zone name is required", Wrap(ErrBadRequest, "Zonenname ist erforderlich")},
	{"rack name is required", Wrap(ErrBadRequest, "Regalname ist erforderlich")},
	{"location code is required", Wrap(ErrBadRequest, "Stellplatz-Code ist erforderlich")},
	{"equipment_id is required for movement", Wrap(ErrBadRequest, "Equipment-ID für Bewegung erforderlich")},
	// Crew domain errors
	{"crew member not found", ErrNotFound},
	{"assignment not found", ErrNotFound},
	{"qualification not found", ErrNotFound},
	{"first_name is required", Wrap(ErrBadRequest, "Vorname ist erforderlich")},
	{"last_name is required", Wrap(ErrBadRequest, "Nachname ist erforderlich")},
	// Document domain errors
	{"template not found", ErrNotFound},
	{"document not found", ErrNotFound},
	{"attachment not found", ErrNotFound},
	{"template name is required", Wrap(ErrBadRequest, "Template-Name ist erforderlich")},
	{"document title is required", Wrap(ErrBadRequest, "Dokumenttitel ist erforderlich")},
	{"document type is required", Wrap(ErrBadRequest, "Dokumenttyp ist erforderlich")},
	{"document number is required", Wrap(ErrBadRequest, "Dokumentnummer ist erforderlich")},
	// Expense domain errors
	{"expense not found", ErrNotFound},
	{"expense category not found", ErrNotFound},
	{"expense already approved", Wrap(ErrConflict, "Ausgabe bereits genehmigt")},
	{"category name is required", Wrap(ErrBadRequest, "Kategoriename ist erforderlich")},
	// Reporting domain errors
	{"report definition not found", ErrNotFound},
	{"report snapshot not found", ErrNotFound},
	{"widget not found", ErrNotFound},
	{"report name is required", Wrap(ErrBadRequest, "Reportname ist erforderlich")},
	{"widget name is required", Wrap(ErrBadRequest, "Widget-Name ist erforderlich")},
	// Maintenance domain errors
	{"maintenance schedule not found", ErrNotFound},
	{"maintenance task not found", ErrNotFound},
	{"task already completed", Wrap(ErrConflict, "Aufgabe bereits abgeschlossen")},
	{"task title is required", Wrap(ErrBadRequest, "Aufgabentitel ist erforderlich")},
	// Transport domain errors
	{"vehicle not found", ErrNotFound},
	{"transport order not found", ErrNotFound},
	{"order already completed", Wrap(ErrConflict, "Transportauftrag bereits abgeschlossen")},
	{"vehicle name is required", Wrap(ErrBadRequest, "Fahrzeugname ist erforderlich")},
	// Insurance domain errors
	{"policy not found", ErrNotFound},
	{"claim not found", ErrNotFound},
	{"policy name is required", Wrap(ErrBadRequest, "Policenname ist erforderlich")},
	// Workflow domain errors
	{"workflow definition not found", ErrNotFound},
	{"workflow instance not found", ErrNotFound},
	{"workflow already completed", Wrap(ErrConflict, "Workflow bereits abgeschlossen")},
	// AI domain errors
	{"prediction not found", ErrNotFound},
	{"suggestion not found", ErrNotFound},
	{"suggestion already processed", Wrap(ErrConflict, "Vorschlag bereits verarbeitet")},
	// Notification domain errors
	{"notification not found", ErrNotFound},
	// Federation domain errors
	{"partner not found", ErrNotFound},
	{"listing not found", ErrNotFound},
	{"federation request not found", ErrNotFound},
	{"partner name is required", Wrap(ErrBadRequest, "Partnername ist erforderlich")},
	// Audit domain errors
	{"audit log not found", ErrNotFound},
	{"audit policy not found", ErrNotFound},
	// Status changes and double bookings
	{"invalid status transition", Wrap(ErrConflict, "Dieser Statuswechsel ist nicht möglich.")},
	{"bereits einem anderen projekt zugewiesen", Wrap(ErrConflict, "Das Gerät ist im gewählten Zeitraum bereits einem anderen Projekt zugewiesen.")},
	{"device already registered", Wrap(ErrConflict, "Scanner-Gerät bereits registriert")},
	{"transfer already completed", Wrap(ErrConflict, "Die Umlagerung ist bereits abgeschlossen oder storniert.")},
	{"only pending suggestions can be changed", Wrap(ErrConflict, "Vorschlag bereits verarbeitet")},
	{"no pricing available", Wrap(ErrConflict, "Für dieses Gerät ist kein Preis hinterlegt.")},
	// Missing or invalid input
	{"target warehouse must be different", Wrap(ErrBadRequest, "Start- und Ziellager müssen verschieden sein.")},
	{"invalid source_warehouse_id", Wrap(ErrBadRequest, "Bitte ein gültiges Startlager wählen.")},
	{"invalid target_warehouse_id", Wrap(ErrBadRequest, "Bitte ein gültiges Ziellager wählen.")},
	{"warehouse_id is required", Wrap(ErrBadRequest, "Bitte ein Lager wählen.")},
	{"zone_id is required", Wrap(ErrBadRequest, "Bitte eine Zone wählen.")},
	{"invalid equipment_id", Wrap(ErrBadRequest, "Bitte ein gültiges Gerät wählen.")},
	{"equipment_id is required", Wrap(ErrBadRequest, "Bitte ein Gerät wählen.")},
	{"invalid project_id", Wrap(ErrBadRequest, "Bitte ein gültiges Projekt wählen.")},
	{"at least one item is required", Wrap(ErrBadRequest, "Bitte mindestens ein Gerät angeben.")},
	{"item_ids is required", Wrap(ErrBadRequest, "Bitte mindestens einen Eintrag wählen.")},
	{"device_id is required", Wrap(ErrBadRequest, "Bitte ein Scanner-Gerät angeben.")},
	{"name must not be empty", Wrap(ErrBadRequest, "Name ist erforderlich")},
	{"name_prefix is required", Wrap(ErrBadRequest, "Bitte einen Namen für die neuen Geräte angeben.")},
	{"key must not be empty", Wrap(ErrBadRequest, "Config-Key ist erforderlich")},
	{"quantity must be", Wrap(ErrBadRequest, "Die Menge muss mindestens 1 sein.")},
	{"quantity_total must be", Wrap(ErrBadRequest, "Die Menge muss mindestens 1 sein.")},
	{"count must be at least 1", Wrap(ErrBadRequest, "Die Anzahl muss mindestens 1 sein.")},
	{"base_price_day must be", Wrap(ErrBadRequest, "Der Tagespreis darf nicht negativ sein.")},
	{"invalid season_start", Wrap(ErrBadRequest, "Ungültiger Saisonbeginn")},
	{"invalid season_end", Wrap(ErrBadRequest, "Ungültiges Saisonende")},
	{"invalid allocated_from", Wrap(ErrBadRequest, "Ungültiges Startdatum")},
	{"invalid allocated_until", Wrap(ErrBadRequest, "Ungültiges Enddatum")},
	{"title is required", Wrap(ErrBadRequest, "Titel ist erforderlich")},
	{"type is required", Wrap(ErrBadRequest, "Typ ist erforderlich")},
	{"input_data is", Wrap(ErrBadRequest, "Die Eingabedaten fehlen oder sind ungültig.")},
	{"output_data is", Wrap(ErrBadRequest, "Die Ausgabedaten fehlen oder sind ungültig.")},
	{"invalid prediction type", Wrap(ErrBadRequest, "Ungültiger Vorhersagetyp")},
	{"confidence must be", Wrap(ErrBadRequest, "Die Sicherheit muss zwischen 0 und 1 liegen.")},
}

func mapDomainError(err error) (*AppError, bool) {
	msg := err.Error()
	for _, m := range domainErrorMappings {
		if containsCI(msg, m.substr) {
			return m.appErr, true
		}
	}
	return nil, false
}

func containsCI(s, substr string) bool {
	// Simple case-insensitive contains without importing strings.
	ls := toLower(s)
	lsub := toLower(substr)
	return len(lsub) <= len(ls) && indexOf(ls, lsub) >= 0
}

func toLower(s string) string {
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

func indexOf(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// Is checks whether the given error (or any wrapped cause) matches the target
// AppError by code.
func Is(err error, target *AppError) bool {
	var appErr *AppError
	return stderrors.As(err, &appErr) && appErr.Code == target.Code
}
