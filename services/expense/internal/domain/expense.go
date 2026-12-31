package domain

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const (
	TypeInvoice       = "invoice"
	TypeReceipt       = "receipt"
	TypeEntertainment = "entertainment"

	// MaxReceiptBytes begrenzt eine Belegdatei auf 10 MB.
	MaxReceiptBytes = 10 << 20

	maxAmount  = 99_999_999_999 // knapp eine Milliarde Euro in Cent
	dateLayout = "2006-01-02"
)

var (
	expenseTypes   = []string{TypeInvoice, TypeReceipt, TypeEntertainment}
	paymentMethods = []string{"bank_transfer", "cash", "card", "paypal", "direct_debit", "other"}
	ibanPattern    = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	vatIDPattern   = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{2,28}$`)
)

func Invalid(message string) error { return apperrors.Wrap(apperrors.ErrBadRequest, message) }

func Conflict(message string) error { return apperrors.Wrap(apperrors.ErrConflict, message) }

// ValidDate prüft ein Datum JJJJ-MM-TT.
func ValidDate(value string) bool {
	parsed, err := time.Parse(dateLayout, value)
	return err == nil && parsed.Year() >= 2000 && parsed.Year() < 2100
}

// Normalize bereinigt die Eingaben, prüft sie und berechnet Steuer und Netto.
func (e *Expense) Normalize() error {
	e.trim()
	if err := e.checkAmounts(); err != nil {
		return err
	}
	if err := e.checkTexts(); err != nil {
		return err
	}
	if !slices.Contains(expenseTypes, e.ExpenseType) {
		return Invalid("Unbekannte Belegart.")
	}
	if !slices.Contains(paymentMethods, e.PaymentMethod) {
		return Invalid("Unbekannte Zahlungsart.")
	}
	if !ValidDate(e.ExpenseDate) {
		return Invalid("Bitte ein gültiges Belegdatum angeben.")
	}
	if e.DueDate != "" && !ValidDate(e.DueDate) {
		return Invalid("Bitte ein gültiges Zahlungsziel angeben.")
	}
	if e.PaidDate != "" {
		if err := checkPaidDate(e.PaidDate); err != nil {
			return err
		}
	}
	if e.VendorIBAN != "" && !ibanPattern.MatchString(e.VendorIBAN) {
		return Invalid("Die IBAN des Lieferanten ist ungültig.")
	}
	if e.VendorVATID != "" && !vatIDPattern.MatchString(e.VendorVATID) {
		return Invalid("Die USt-IdNr. des Lieferanten ist ungültig.")
	}
	if e.ExpenseType == TypeEntertainment && (e.EntertainmentLocation == "" || e.EntertainmentReason == "" || e.EntertainmentGuests == "") {
		return Invalid("Bei Bewirtung sind Ort, Anlass und Teilnehmer Pflichtangaben.")
	}
	e.CalculateTax()
	return e.normalizeReview()
}

// CalculateTax rechnet die Steuer aus dem Bruttobetrag heraus. Trinkgeld enthält keine Steuer.
func (e *Expense) CalculateTax() {
	divisor := int64(10000 + e.VATRate)
	e.VATAmount = ((e.Amount-e.TipAmount)*int64(e.VATRate)*2 + divisor) / (2 * divisor)
	e.NetAmount = e.Amount - e.VATAmount
}

func (e *Expense) trim() {
	for _, field := range []*string{&e.Description, &e.Vendor, &e.ReceiptNumber, &e.BookingAccount, &e.Notes,
		&e.EntertainmentLocation, &e.EntertainmentReason, &e.EntertainmentGuests} {
		*field = strings.TrimSpace(*field)
	}
	e.VendorIBAN = compact(e.VendorIBAN)
	e.VendorVATID = compact(e.VendorVATID)
	if e.ExpenseType != TypeEntertainment {
		e.EntertainmentLocation, e.EntertainmentReason, e.EntertainmentGuests, e.TipAmount = "", "", "", 0
	}
}

func compact(value string) string {
	return strings.ToUpper(strings.Join(strings.Fields(value), ""))
}

func (e *Expense) checkAmounts() error {
	switch {
	case e.Amount <= 0:
		return Invalid("Der Betrag muss größer als null sein.")
	case e.Amount > maxAmount:
		return Invalid("Der Betrag ist zu groß.")
	case e.TipAmount < 0 || e.TipAmount >= e.Amount:
		return Invalid("Das Trinkgeld muss kleiner als der Gesamtbetrag sein.")
	case e.VATRate < 0 || e.VATRate > 3000:
		return Invalid("Der Steuersatz muss zwischen 0 und 30 Prozent liegen.")
	case e.Currency != "EUR":
		return Invalid("Belege werden in Euro erfasst.")
	}
	return nil
}

func (e *Expense) checkTexts() error {
	if e.Description == "" {
		return Invalid("Bitte eine Beschreibung angeben.")
	}
	for _, field := range []struct {
		label, value string
		max          int
	}{
		{"Beschreibung", e.Description, 500},
		{"Lieferant", e.Vendor, 255},
		{"Belegnummer", e.ReceiptNumber, 100},
		{"Buchungskonto", e.BookingAccount, 20},
		{"Bemerkung", e.Notes, 5000},
		{"Ort der Bewirtung", e.EntertainmentLocation, 255},
		{"Anlass", e.EntertainmentReason, 500},
		{"Teilnehmer", e.EntertainmentGuests, 2000},
	} {
		if err := CheckText(field.label, field.value, field.max); err != nil {
			return err
		}
	}
	return nil
}

// CheckText prüft Länge und verhindert Zeichen, die PostgreSQL ablehnt.
func CheckText(label, value string, max int) error {
	if utf8.RuneCountInString(value) > max {
		return Invalid(label + " ist zu lang.")
	}
	if strings.ContainsRune(value, 0) || !utf8.ValidString(value) {
		return Invalid(label + " enthält ungültige Zeichen.")
	}
	return nil
}

func (e *Expense) CanEdit() error {
	if e.Booked() {
		return Conflict("Freigegebene Belege sind festgeschrieben. Bitte stornieren und neu erfassen.")
	}
	return nil
}

// Booked meldet, dass der Beleg festgeschrieben ist: Er wird weder geändert noch gelöscht.
func (e *Expense) Booked() bool { return e.Status == StatusApproved || e.Status == StatusCancelled }

// Cancel storniert einen freigegebenen Beleg. Alle Angaben und Dateien bleiben erhalten.
func (e *Expense) Cancel(by uuid.UUID, reason string, now time.Time) error {
	if e.Status != StatusApproved {
		return Conflict("Nur freigegebene Belege können storniert werden.")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Invalid("Bitte einen Grund für das Storno angeben.")
	}
	if err := CheckText("Grund", reason, 1000); err != nil {
		return err
	}
	e.Status, e.CancellationReason, e.CancelledBy, e.CancelledAt = StatusCancelled, reason, &by, &now
	return nil
}

func (e *Expense) Approve(by uuid.UUID, now time.Time) error {
	if e.Status != StatusPending {
		return Conflict("Nur offene Belege können freigegeben werden.")
	}
	if err := e.checkReviewed(); err != nil {
		return err
	}
	e.Status, e.ApprovedBy, e.ApprovedAt = StatusApproved, &by, &now
	return nil
}

func (e *Expense) Reject(reason string) error {
	if e.Status != StatusPending {
		return Conflict("Nur offene Belege können abgelehnt werden.")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Invalid("Bitte einen Grund für die Ablehnung angeben.")
	}
	if err := CheckText("Grund", reason, 1000); err != nil {
		return err
	}
	e.Status, e.RejectionReason = StatusRejected, reason
	return nil
}

// Reopen nimmt eine Ablehnung zurück.
func (e *Expense) Reopen() error {
	if err := e.CanEdit(); err != nil {
		return err
	}
	if e.Status == StatusPending {
		return Conflict("Der Beleg ist bereits offen.")
	}
	e.Status, e.RejectionReason, e.ApprovedBy, e.ApprovedAt = StatusPending, "", nil, nil
	return nil
}

// ReceiptType bestimmt den Dateityp allein anhand des Inhalts.
func ReceiptType(content []byte) (string, error) {
	switch {
	case len(content) == 0:
		return "", Invalid("Die Datei ist leer.")
	case len(content) > MaxReceiptBytes:
		return "", apperrors.New("BODY_TOO_LARGE", "Die Datei darf höchstens 10 MB groß sein.", http.StatusRequestEntityTooLarge)
	}
	switch kind := http.DetectContentType(content); kind {
	case "application/pdf", "image/jpeg", "image/png":
		return kind, nil
	}
	return "", apperrors.New("UNSUPPORTED_FILE", "Es sind nur PDF-, JPEG- und PNG-Dateien erlaubt.", http.StatusUnsupportedMediaType)
}
