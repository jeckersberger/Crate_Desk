package domain

import (
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const maxNoteLength = 10000

var languageCode = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

func invalid(message string) error {
	return errors.Wrap(errors.ErrBadRequest, message)
}

type textField struct {
	label string
	value *string
	max   int
}

// tidy trims the values and rejects what the columns cannot hold.
func tidy(fields []textField) error {
	for _, field := range fields {
		*field.value = strings.TrimSpace(*field.value)
		if !utf8.ValidString(*field.value) || strings.ContainsRune(*field.value, 0) {
			return invalid(field.label + " enthält ungültige Zeichen")
		}
		if utf8.RuneCountInString(*field.value) > field.max {
			return invalid(field.label + " darf höchstens " + strconv.Itoa(field.max) + " Zeichen lang sein")
		}
	}
	return nil
}

func validEmail(value string) error {
	if value == "" {
		return nil
	}
	if address, err := mail.ParseAddress(value); err != nil || address.Address != value {
		return invalid("E-Mail-Adresse ist ungültig")
	}
	return nil
}

// maxPage keeps the row offset far away from the limits of the database.
const maxPage = 1000000

// Normalize sets defaults and rejects what the database would answer with an error.
func (f *CustomerFilter) Normalize() error {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 20
	}
	if f.Page > maxPage {
		return invalid("Seitenzahl ist zu groß")
	}
	return tidy([]textField{{"Suchbegriff", &f.Search, 255}})
}

// Normalize trims all texts, completes the website address and checks the customer.
func (c *Customer) Normalize() error {
	err := tidy([]textField{
		{"Name", &c.CompanyName, 255}, {"Kundennummer", &c.CustomerNumber, 50}, {"E-Mail-Adresse", &c.Email, 255},
		{"Telefon", &c.Phone, 100}, {"Mobil", &c.Mobile, 100}, {"Internetseite", &c.Website, 240},
		{"Straße", &c.BillingAddressStreet, 255}, {"Ort", &c.BillingAddressCity, 100}, {"Postleitzahl", &c.BillingAddressZip, 20}, {"Land", &c.BillingAddressCountry, 100},
		{"Straße (Lieferanschrift)", &c.ShippingAddressStreet, 255}, {"Ort (Lieferanschrift)", &c.ShippingAddressCity, 100},
		{"Postleitzahl (Lieferanschrift)", &c.ShippingAddressZip, 20}, {"Land (Lieferanschrift)", &c.ShippingAddressCountry, 100},
		{"Steuernummer", &c.TaxNumber, 50}, {"Leitweg-ID", &c.LeitwegID, 46},
		{"Elektronische Adresse", &c.ElectronicAddress, 255}, {"Kennung der elektronischen Adresse", &c.ElectronicAddressScheme, 4}, {"Notizen", &c.Notes, maxNoteLength},
	})
	if err != nil {
		return err
	}
	if c.CompanyName == "" {
		return invalid("Name ist erforderlich")
	}
	// Which languages documents exist in is known to the invoice service; unknown ones print in German.
	if c.DocumentLanguage = strings.TrimSpace(c.DocumentLanguage); c.DocumentLanguage != "" && !languageCode.MatchString(c.DocumentLanguage) {
		return invalid("Die Sprache der Belege ist ungültig")
	}
	if c.DiscountBP < 0 || c.DiscountBP > 10000 {
		return invalid("Der Rabatt muss zwischen 0 und 100 Prozent liegen")
	}
	if c.Website != "" {
		if !strings.Contains(c.Website, "://") {
			c.Website = "https://" + c.Website
		}
		// Only web addresses: the value becomes a link in the interface.
		if parsed, err := url.Parse(c.Website); err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			return invalid("Internetseite ist ungültig")
		}
	}
	if err := c.normalizeInvoicing(); err != nil {
		return err
	}
	return validEmail(c.Email)
}

// SetTaxID accepts the former combined field and sorts the value into VAT ID or tax number.
func (c *Customer) SetTaxID(value string) {
	c.VatID, c.TaxNumber = "", strings.TrimSpace(value)
	if vatID := einvoice.NormalizeVatID(value); einvoice.KnownVatID(vatID) {
		c.VatID, c.TaxNumber = vatID, ""
	}
}

// normalizeInvoicing checks what invoices take over from the customer.
func (c *Customer) normalizeInvoicing() error {
	c.VatID = einvoice.NormalizeVatID(c.VatID)
	if c.VatID != "" && !einvoice.ValidVatID(c.VatID) {
		return invalid("Die USt-IdNr. ist ungültig. Sie beginnt mit dem Länderkürzel, zum Beispiel DE123456789; eine Steuernummer gehört in das eigene Feld")
	}
	if c.TaxID = c.VatID; c.TaxID == "" {
		c.TaxID = c.TaxNumber
	}
	if c.LeitwegID != "" && !einvoice.ValidLeitwegID(c.LeitwegID) {
		return invalid("Die Leitweg-ID ist ungültig. Bitte Aufbau und Prüfziffer prüfen, Beispiel: 04011000-1234512345-06")
	}
	c.ElectronicAddressScheme = strings.ToUpper(c.ElectronicAddressScheme)
	switch {
	case c.ElectronicAddress == "":
		c.ElectronicAddressScheme = ""
		return nil
	case c.ElectronicAddressScheme == "" && strings.Contains(c.ElectronicAddress, "@"):
		c.ElectronicAddressScheme = einvoice.SchemeEmail
	case !einvoice.KnownAddressScheme(c.ElectronicAddressScheme):
		return invalid("Bitte zur elektronischen Adresse eine gültige Kennung angeben, zum Beispiel EM für E-Mail")
	}
	if c.ElectronicAddressScheme == einvoice.SchemeEmail && validEmail(c.ElectronicAddress) != nil {
		return invalid("Die elektronische Adresse ist keine gültige E-Mail-Adresse")
	}
	return nil
}

// Normalize trims all texts and checks the contact person.
func (c *Contact) Normalize() error {
	err := tidy([]textField{
		{"Vorname", &c.FirstName, 100}, {"Nachname", &c.LastName, 100}, {"E-Mail-Adresse", &c.Email, 255},
		{"Telefon", &c.Phone, 100}, {"Mobil", &c.Mobile, 100}, {"Funktion", &c.Position, 100}, {"Notizen", &c.Notes, maxNoteLength},
	})
	if err != nil {
		return err
	}
	if c.FirstName == "" || c.LastName == "" {
		return invalid("Vor- und Nachname sind erforderlich")
	}
	return validEmail(c.Email)
}

// Normalize trims and checks the note.
func (n *ContactNote) Normalize() error {
	if err := tidy([]textField{{"Notiz", &n.Content, maxNoteLength}}); err != nil {
		return err
	}
	if n.Content == "" {
		return invalid("Notizinhalt ist erforderlich")
	}
	return nil
}
