package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"
	_ "time/tzdata" // Zeitzone Europe/Berlin auch ohne Systemdaten
	"unicode/utf8"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const isoDate = "2006-01-02"

// Grenzen für Eingaben; sie halten alle Berechnungen sicher in int64.
const (
	maxItems       = 500
	maxQuantity    = 100_000_000         // 100.000 in Tausendsteln
	maxUnitPrice   = 1_000_000_000       // 10 Mio. Euro
	maxTotal       = 100_000_000_000_000 // 1 Bio. Euro
	maxVatRate     = 3_000
	maxNameLength  = 200
	maxTextLength  = 5_000
	maxShortLength = 500
)

var berlin = mustLocation("Europe/Berlin")

func mustLocation(name string) *time.Location {
	location, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return location
}

func nowBerlin() time.Time { return time.Now().In(berlin) }

// Today ist das heutige Datum in Deutschland (YYYY-MM-DD).
func Today() string { return nowBerlin().Format(isoDate) }

func addDays(date string, days int) string {
	t, err := time.Parse(isoDate, date)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, days).Format(isoDate)
}

func daysBetween(from, to string) int {
	a, errA := time.Parse(isoDate, from)
	b, errB := time.Parse(isoDate, to)
	if errA != nil || errB != nil {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

func badRequest(format string, args ...any) error {
	return apperrors.Wrap(apperrors.ErrBadRequest, fmt.Sprintf(format, args...))
}

func conflict(format string, args ...any) error {
	return apperrors.Wrap(apperrors.ErrConflict, fmt.Sprintf(format, args...))
}

// CompanyProvider liefert die Firmendaten der angemeldeten Firma.
type CompanyProvider interface {
	Current(ctx context.Context, authorization string) (*domain.Issuer, error)
}

// Attachment ist ein Anhang; ohne MimeType ist es ein PDF.
type Attachment struct {
	Filename string
	MimeType string
	Data     []byte
}

// Mail ist eine ausgehende E-Mail.
type Mail struct {
	To          string
	Subject     string
	HTML        string
	Attachments []Attachment
}

// Mailer versendet E-Mails; nil bedeutet vom Mailserver angenommen.
type Mailer interface {
	Send(ctx context.Context, authorization string, message Mail) error
}

func validateDate(label, value string, required bool) error {
	if value == "" && !required {
		return nil
	}
	date, err := time.Parse(isoDate, value)
	if err != nil || date.Year() < 2000 || date.Year() > 2100 {
		return badRequest("%s ist kein gültiges Datum (JJJJ-MM-TT).", label)
	}
	return nil
}

func validateLength(label, value string, limit int) error {
	if utf8.RuneCountInString(value) > limit {
		return badRequest("%s ist zu lang (höchstens %d Zeichen).", label, limit)
	}
	if strings.ContainsRune(value, 0) {
		return badRequest("%s enthält ungültige Zeichen.", label)
	}
	return nil
}

func validateEmail(value string) error {
	if value == "" {
		return nil
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || len(value) > 254 {
		return badRequest("Die E-Mail-Adresse ist ungültig.")
	}
	return nil
}

func validateVatRate(rate int64) error {
	if rate < 0 || rate > maxVatRate {
		return badRequest("Der Steuersatz muss zwischen 0 und 30 %% liegen.")
	}
	return nil
}

func validateDiscount(discount int64) error {
	if discount < 0 || discount > domain.BasisPoints {
		return badRequest("Der Rabatt muss zwischen 0 und 100 %% liegen.")
	}
	return nil
}

// validateCashDiscount prüft vereinbartes Skonto: Satz und Frist gehören zusammen.
func validateCashDiscount(terms domain.CashDiscount) error {
	if terms == (domain.CashDiscount{}) {
		return nil
	}
	if terms.CashDiscountPct < 1 || terms.CashDiscountPct > 2000 || terms.CashDiscountDays < 1 || terms.CashDiscountDays > 365 {
		return badRequest("Skonto braucht einen Satz bis 20 %% und eine Frist zwischen 1 und 365 Tagen.")
	}
	return nil
}

func validateCustomer(name, email, address string) error {
	if strings.TrimSpace(name) == "" {
		return badRequest("Kundenname ist erforderlich.")
	}
	if err := validateLength("Der Kundenname", name, maxNameLength); err != nil {
		return err
	}
	if err := validateLength("Die Anschrift", address, maxShortLength); err != nil {
		return err
	}
	return validateEmail(email)
}

// ItemRequest ist eine Position in Rechnung oder Angebot. Die Menge hat bis zu
// drei Nachkommastellen, etwa 2.5 Stunden. Preise in Cent,
// Steuersatz und Rabatt in Basispunkten; ohne Steuersatz gilt der des Belegs.
type ItemRequest struct {
	domain.Usage
	Description string          `json:"description"`
	Quantity    domain.Quantity `json:"quantity"`
	Unit        string          `json:"unit"`
	UnitPrice   int64           `json:"unit_price"`
	VatRate     *int64          `json:"vat_rate"`
	DiscountPct int64           `json:"discount_pct"`
	Position    int             `json:"position"`
	EquipmentID *uuid.UUID      `json:"equipment_id"`
	// Article gibt es nur in Angeboten: Gerät, Gerätetyp oder Set.
	Article *domain.ArticleRef `json:"article"`
}

func (r *ItemRequest) normalize(index int, defaultRate int64, taxFree bool) (int64, error) {
	r.Description = strings.TrimSpace(r.Description)
	r.Unit = strings.TrimSpace(r.Unit)
	if r.Description == "" {
		return 0, badRequest("Position %d: Beschreibung ist erforderlich.", index)
	}
	if err := validateLength(fmt.Sprintf("Position %d: Die Beschreibung", index), r.Description, 2000); err != nil {
		return 0, err
	}
	if err := validateLength(fmt.Sprintf("Position %d: Die Einheit", index), r.Unit, 30); err != nil {
		return 0, err
	}
	if quantity := r.Quantity.Thousandths(); quantity < 1 || quantity > maxQuantity {
		return 0, badRequest("Position %d: Die Menge muss größer als 0 und höchstens 100.000 sein.", index)
	}
	if !r.Article.Valid() {
		return 0, badRequest("Position %d: Der Artikel ist ungültig.", index)
	}
	if r.Article != nil && r.Quantity.Thousandths()%1000 != 0 {
		return 0, badRequest("Position %d: Geräte und Sets gibt es nur in ganzen Stücken.", index)
	}
	if r.UnitPrice < 0 || r.UnitPrice > maxUnitPrice {
		return 0, badRequest("Position %d: Der Einzelpreis muss zwischen 0 und 10 Mio. Euro liegen.", index)
	}
	if err := validateDiscount(r.DiscountPct); err != nil {
		return 0, err
	}
	if r.Unit == "" {
		r.Unit = "Stück"
	}
	if err := normalizeUsage(&r.Usage, index, r.UnitPrice); err != nil {
		return 0, err
	}
	if r.Position < 0 || r.Position > 100_000 {
		return 0, badRequest("Position %d: Die Reihenfolge ist ungültig.", index)
	}
	rate := defaultRate
	if r.VatRate != nil {
		rate = *r.VatRate
	}
	if taxFree {
		rate = 0
	}
	return rate, validateVatRate(rate)
}

// normalizeUsage prüft Abschnitt und Dauer einer Position.
func normalizeUsage(usage *domain.Usage, index int, unitPrice int64) error {
	usage.DurationUnit, usage.Category, usage.Contents = strings.TrimSpace(usage.DurationUnit), strings.TrimSpace(usage.Category), strings.TrimSpace(strings.ReplaceAll(usage.Contents, "\r", ""))
	if !usage.KnownSection() {
		return badRequest("Position %d: Der Abschnitt ist unbekannt.", index)
	}
	if usage.Section != domain.SectionRental {
		usage.Category = ""
	}
	if err := validateLength(fmt.Sprintf("Position %d: Die Kategorie", index), usage.Category, 100); err != nil {
		return err
	}
	if err := validateLength(fmt.Sprintf("Position %d: Der Inhalt", index), usage.Contents, 5000); err != nil {
		return err
	}
	if duration := usage.Duration.Thousandths(); duration < 0 || duration > maxQuantity {
		return badRequest("Position %d: Die Dauer muss zwischen 0 und 100.000 liegen.", index)
	}
	if err := validateLength(fmt.Sprintf("Position %d: Die Einheit der Dauer", index), usage.DurationUnit, 30); err != nil {
		return err
	}
	if !usage.Timed() {
		usage.DurationUnit, usage.DurationRate = "", 0
		return nil
	}
	if usage.DurationUnit == "" {
		usage.DurationUnit = "Tage"
	}
	if usage.DurationRate < 0 || usage.DurationRate > maxUnitPrice || !usage.RateFits(unitPrice) {
		return badRequest("Position %d: Der Preis je Zeiteinheit passt nicht zu Dauer und Einzelpreis.", index)
	}
	return nil
}

func validateTotals(totals domain.Totals) error {
	if totals.Net > maxTotal || totals.Gross > maxTotal {
		return badRequest("Die Gesamtsumme ist zu groß.")
	}
	return nil
}

func pick[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

func isNotFound(err error) bool {
	var appErr *apperrors.AppError
	return errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusNotFound
}
