package einvoice

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	nsCII        = "urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100"
	nsRAM        = "urn:un:unece:uncefact:data:standard:ReusableAggregateBusinessInformationEntity:100"
	nsUBLInvoice = "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
	nsUBLCredit  = "urn:oasis:names:specification:ubl:schema:xsd:CreditNote-2"
)

// Received ist eine gelesene E-Rechnung samt dem XML, aus dem sie stammt.
type Received struct {
	Document *Document
	XML      []byte
	FromPDF  bool
}

// Read erkennt XML oder PDF mit eingebettetem XML am Inhalt und liest die Rechnung.
func Read(content []byte) (*Received, error) {
	if bytes.HasPrefix(content, []byte("%PDF-")) {
		raw, err := extractXML(content)
		if err != nil {
			return nil, err
		}
		document, err := Unmarshal(raw)
		return &Received{document, raw, true}, err
	}
	document, err := Unmarshal(content)
	return &Received{document, content, false}, err
}

// Unmarshal liest eine Rechnung im Format CII oder UBL.
func Unmarshal(raw []byte) (*Document, error) {
	root, err := parseTree(raw)
	if err != nil {
		return nil, err
	}
	r := &reader{}
	var document *Document
	switch {
	case root.space == nsCII && root.name == "CrossIndustryInvoice":
		document = r.cii(root)
	case root.space == nsUBLInvoice && root.name == "Invoice", root.space == nsUBLCredit && root.name == "CreditNote":
		document = r.ubl(root)
	default:
		return nil, errors.New("die Datei ist keine XRechnung, ZUGFeRD- oder Factur-X-Rechnung")
	}
	if r.err != nil {
		return nil, r.err
	}
	if document.Number == "" || document.IssueDate == "" || document.Seller.Name == "" {
		return nil, errors.New("in der E-Rechnung fehlen Rechnungsnummer, Datum oder Rechnungssteller")
	}
	if len(document.Currency) != 3 {
		return nil, errors.New("in der E-Rechnung fehlt eine gültige Währung")
	}
	return document, nil
}

// reader merkt sich den ersten Fehler, damit die Zuordnungen lesbar bleiben.
type reader struct{ err error }

func (r *reader) fail(label string, err error) {
	if err != nil && r.err == nil {
		r.err = fmt.Errorf("%s: %w", label, err)
	}
}

func (r *reader) cents(label, value string) int64 {
	if value == "" {
		return 0
	}
	cents, err := parseCents(value)
	r.fail(label, err)
	return cents
}

func (r *reader) number(label, value string) string {
	if value != "" {
		_, err := parseDecimal(value)
		r.fail(label, err)
	}
	return value
}

// date liest JJJJ-MM-TT (UBL, wahlweise mit Zeitzone) und JJJJMMTT (CII, Format 102).
func (r *reader) date(label, value string) string {
	if value == "" {
		return ""
	}
	if len(value) > 10 && value[4] == '-' {
		value = value[:10]
	}
	for _, layout := range []string{"2006-01-02", "20060102"} {
		if date, err := time.Parse(layout, value); err == nil && date.Year() >= 1900 && date.Year() < 2200 {
			return date.Format("2006-01-02")
		}
	}
	r.fail(label, fmt.Errorf("ungültiges Datum %q", shorten(value, 20)))
	return ""
}

func texts(nodes []*node) []string {
	result := []string{}
	for _, entry := range nodes {
		if entry.text != "" {
			result = append(result, entry.text)
		}
	}
	return result
}

func joined(separator string, values ...string) string {
	kept := []string{}
	for _, value := range values {
		if value != "" {
			kept = append(kept, value)
		}
	}
	return strings.Join(kept, separator)
}
