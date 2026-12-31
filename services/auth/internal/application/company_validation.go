package application

import (
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

var (
	countryPattern  = regexp.MustCompile(`^[A-Z]{2}$`)
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	slugPattern     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,98}[a-z0-9])?$`)
)

// normalize trims the submitted company fields and rejects what the columns of
// the tenants table cannot hold.
func (r *UpdateTenantRequest) normalize() error {
	rules := []lengthRule{
		{"Firmenname", r.Name, 255}, {"E-Mail", r.Email, 255}, {"Telefonnummer", r.Phone, 50},
		{"Straße", r.AddressStreet, 255}, {"Ort", r.AddressCity, 100}, {"Postleitzahl", r.AddressZip, 20},
		{"Land", r.AddressCountry, 2}, {"Steuernummer", r.TaxNumber, 50}, {"USt-IdNr.", r.VatID, 30},
		{"IBAN", r.IBAN, 34}, {"BIC", r.BIC, 11}, {"Bankname", r.BankName, 100}, {"Logo-Adresse", r.LogoURL, 500},
		{"Währung", r.Currency, 3}, {"Sprache", r.Locale, 10}, {"Zeitzone", r.Timezone, 50}, {"Rechnungskürzel", r.InvoicePrefix, 20},
	}
	for _, rule := range rules {
		if rule.value != nil {
			*rule.value = strings.TrimSpace(*rule.value)
		}
	}
	for _, compact := range []*string{r.IBAN, r.BIC, r.VatID} {
		if compact != nil {
			*compact = strings.ToUpper(strings.ReplaceAll(*compact, " ", ""))
		}
	}
	for _, code := range []*string{r.AddressCountry, r.Currency} {
		if code != nil {
			*code = strings.ToUpper(*code)
		}
	}
	if err := checkLengths(rules...); err != nil {
		return err
	}
	if r.Name != nil && *r.Name == "" {
		return badRequest("Firmenname darf nicht leer sein")
	}
	if r.Email != nil && *r.Email != "" {
		if err := validateEmail(*r.Email); err != nil {
			return err
		}
	}
	if r.AddressCountry != nil && !countryPattern.MatchString(*r.AddressCountry) {
		return badRequest("Land muss ein zweistelliges Länderkürzel sein, zum Beispiel DE")
	}
	if r.Currency != nil && !currencyPattern.MatchString(*r.Currency) {
		return badRequest("Währung muss ein dreistelliges Kürzel sein, zum Beispiel EUR")
	}
	if r.Timezone != nil {
		if _, err := time.LoadLocation(*r.Timezone); err != nil || *r.Timezone == "" {
			return badRequest("Unbekannte Zeitzone")
		}
	}
	if r.LogoURL != nil && *r.LogoURL != "" {
		if parsed, err := url.Parse(*r.LogoURL); err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return badRequest("Die Logo-Adresse muss mit https:// beginnen")
		}
	}
	return nil
}

func (r *SetupCompleteRequest) validate() error {
	for _, field := range []*string{&r.Company.Name, &r.Company.Slug, &r.Company.Email, &r.Company.Phone,
		&r.Admin.Email, &r.Admin.FirstName, &r.Admin.LastName, &r.Industry} {
		*field = strings.TrimSpace(*field)
	}
	if r.Company.Name == "" {
		return badRequest("Firmenname darf nicht leer sein")
	}
	if !slugPattern.MatchString(r.Company.Slug) {
		return badRequest("Die Firmenkennung darf nur Kleinbuchstaben, Ziffern und Bindestriche enthalten")
	}
	if err := checkLengths(
		lengthRule{"Firmenname", &r.Company.Name, 255}, lengthRule{"Telefonnummer", &r.Company.Phone, 50},
		lengthRule{"Vorname", &r.Admin.FirstName, 100}, lengthRule{"Nachname", &r.Admin.LastName, 100},
		lengthRule{"Branche", &r.Industry, 50},
	); err != nil {
		return err
	}
	if r.Company.Email != "" {
		if err := validateEmail(r.Company.Email); err != nil {
			return err
		}
	}
	if err := validateEmail(r.Admin.Email); err != nil {
		return err
	}
	return validatePassword(r.Admin.Password)
}

func validateEmail(email string) error {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len([]rune(email)) > 255 {
		return domain.ErrInvalidEmail
	}
	return nil
}
