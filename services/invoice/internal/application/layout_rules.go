package application

import (
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Schlüssel der Angaben, die je Belegart ein- und ausgeschaltet werden können.
const (
	optSenderLine      = "sender_line"
	optPageNumbers     = "page_numbers"
	optFoldingMarks    = "folding_marks"
	optContactPerson   = "contact_person"
	optCustomerNumber  = "customer_number"
	optProject         = "project"
	optRentalPeriod    = "rental_period"
	optDeliveryAddress = "delivery_address"
	optItemDetails     = "item_details"
	optPaymentTerms    = "payment_terms"
	optGiroCode        = "giro_code"
	optSignature       = "signature"
	optCover           = "cover_page"
	optCategories      = "categories"
	optContents        = "contents"
	optWeight          = "weight"
)

// Spalten der Positionstabelle.
const (
	colPosition    = "position"
	colDescription = "description"
	colSerial      = "serial_number"
	colQuantity    = "quantity"
	colUnit        = "unit"
	colDuration    = "duration"
	colUnitPrice   = "unit_price"
	colDiscount    = "discount"
	colVat         = "vat"
	colTotal       = "total"
	colReturned    = "returned"
	colDamaged     = "damaged"
	colOpen        = "open"
	colNote        = "note"
)

// Choice ist ein Auswahlwert mit Beschriftung für die Oberfläche.
type Choice struct {
	Key   string `json:"key"`
	Label string `json:"label" translate:"true"`
	Hint  string `json:"hint,omitempty" translate:"true"`
	// Reason erklärt, warum sich die Angabe nicht abschalten lässt; leer bedeutet frei wählbar.
	Reason string `json:"reason,omitempty" translate:"true"`
}

// BlockRule beschreibt einen Pflichtblock und seine erlaubten Plätze.
type BlockRule struct {
	Choice
	Slots []string `json:"slots"`
}

// DocumentRule beschreibt, was sich bei einer Belegart einstellen lässt.
type DocumentRule struct {
	Choice
	Columns []Choice `json:"columns"`
	Options []Choice `json:"options"`
	Always  []Choice `json:"always"`
}

// LayoutRules sind alle festen Vorgaben. Die Oberfläche zeigt nur, was hier steht;
// geprüft wird beim Speichern gegen dieselben Listen.
type LayoutRules struct {
	Documents    []DocumentRule `json:"documents"`
	Blocks       []BlockRule    `json:"blocks"`
	Slots        []Choice       `json:"slots"`
	Fonts        []Choice       `json:"fonts"`
	Placeholders []Choice       `json:"placeholders"`
	Positions    []Choice       `json:"positions"`
	// Languages sind die Sprachen der Belege, Wording die festen Übersetzungen je Sprache.
	Languages []Choice                     `json:"languages"`
	Wording   map[string]map[string]string `json:"wording"`
	MaxTexts  int                          `json:"max_texts"`
	MaxText   int                          `json:"max_text"`
	MaxFooter int                          `json:"max_footer"`
}

const (
	maxLayoutTexts  = 10
	maxLayoutText   = 2_000
	maxLayoutTitle  = 100
	maxFooterText   = 400
	maxFooterLines  = 8
	maxFooterCount  = 4
	maxColumnLabel  = 30
	reasonInvoice   = "Pflichtangabe auf Rechnungen (§ 14 Umsatzsteuergesetz)."
	reasonLetter    = "Pflichtangabe auf Geschäftsbriefen, bei Rechnungen auch nach § 14 Umsatzsteuergesetz."
	reasonContent   = "Ohne diese Angabe ist nicht erkennbar, worum es geht."
	reasonTaxNote   = "Der Hinweis auf § 19 oder auf die Steuerschuld des Kunden ist gesetzlich vorgeschrieben, sobald er zutrifft."
	reasonCorrected = "Eine Korrektur muss sich eindeutig auf die ursprüngliche Rechnung beziehen."
)

var layoutLabels = map[string]string{
	domain.LayoutQuote: "Angebot", domain.LayoutOrderConfirmation: "Auftragsbestätigung", domain.LayoutInvoice: "Rechnung",
	domain.LayoutPartialInvoice: "Teil- und Abschlagsrechnung", domain.LayoutCreditNote: "Gutschrift und Storno", domain.LayoutDunning: "Mahnung",
	domain.LayoutDeliveryNote: "Lieferschein", domain.LayoutReturnNote: "Rückgabeschein", domain.LayoutDeposit: "Kautionsquittung",
}

var (
	headerSlots = []string{domain.SlotHeaderLeft, domain.SlotHeaderCenter, domain.SlotHeaderRight}
	footerSlots = []string{domain.SlotFooter1, domain.SlotFooter2, domain.SlotFooter3, domain.SlotFooter4}
)

func slots(groups ...[]string) (result []string) {
	for _, group := range groups {
		result = append(result, group...)
	}
	return result
}

var blockRules = []BlockRule{
	{Choice{Key: domain.BlockCompany, Label: "Firmenname und Anschrift", Reason: reasonLetter}, slots(headerSlots, []string{domain.SlotInfo}, footerSlots)},
	{Choice{Key: domain.BlockDocument, Label: "Belegnummer, Datum und Zeitraum", Reason: reasonInvoice}, slots([]string{domain.SlotInfo, domain.SlotBelowTitle}, headerSlots)},
	{Choice{Key: domain.BlockTax, Label: "Steuernummer und USt-IdNr.", Reason: reasonInvoice}, slots(headerSlots, []string{domain.SlotInfo, domain.SlotBelowTotals}, footerSlots)},
	{Choice{Key: domain.BlockRegister, Label: "Handelsregister und Geschäftsführung", Reason: "Pflichtangabe auf Geschäftsbriefen eingetragener Firmen."}, slots(headerSlots, []string{domain.SlotInfo, domain.SlotBelowTotals}, footerSlots)},
	{Choice{Key: domain.BlockBank, Label: "Bankverbindung", Reason: "Ohne Bankverbindung kann der Kunde nicht überweisen."}, slots([]string{domain.SlotInfo, domain.SlotBelowTotals}, footerSlots)},
	{Choice{Key: domain.BlockTaxNote, Label: "Hinweis nach § 19 oder Steuerschuld des Kunden", Reason: reasonTaxNote}, slots([]string{domain.SlotBelowTotals, domain.SlotBelowTitle}, footerSlots)},
}

var slotLabels = []Choice{
	{Key: domain.SlotHeaderLeft, Label: "Kopf links"}, {Key: domain.SlotHeaderCenter, Label: "Kopf Mitte"}, {Key: domain.SlotHeaderRight, Label: "Kopf rechts"},
	{Key: domain.SlotInfo, Label: "Neben der Kundenanschrift"}, {Key: domain.SlotBelowTitle, Label: "Unter der Überschrift"}, {Key: domain.SlotBelowTotals, Label: "Unter den Summen"},
	{Key: domain.SlotFooter1, Label: "Fußzeile, Spalte 1"}, {Key: domain.SlotFooter2, Label: "Fußzeile, Spalte 2"}, {Key: domain.SlotFooter3, Label: "Fußzeile, Spalte 3"}, {Key: domain.SlotFooter4, Label: "Fußzeile, Spalte 4"},
}

var textPositions = []Choice{
	{Key: "before_items", Label: "Vor den Positionen"}, {Key: "after_totals", Label: "Nach den Summen"},
	{Key: "before_footer", Label: "Unten auf der letzten Seite"}, {Key: "last_page", Label: "Auf einer eigenen letzten Seite"},
}

var optionLabels = map[string]Choice{
	optSenderLine:      {Label: "Absenderzeile über der Kundenanschrift", Hint: "Kleine Zeile, die im Fenster des Briefumschlags zu sehen ist."},
	optPageNumbers:     {Label: "Seitenzahlen"},
	optFoldingMarks:    {Label: "Faltmarken am linken Rand"},
	optContactPerson:   {Label: "Ansprechpartner", Hint: "Name, Telefon und E-Mail."},
	optCustomerNumber:  {Label: "Kundennummer"},
	optProject:         {Label: "Projektname und Projektnummer"},
	optRentalPeriod:    {Label: "Mietzeitraum und Mietdauer", Hint: "Steht einmal oben. An der Position erscheint nur, was davon abweicht."},
	optDeliveryAddress: {Label: "Lieferanschrift", Hint: "Veranstaltungsort des Projekts, sonst die Lieferanschrift des Kunden."},
	optItemDetails:     {Label: "Zusatzzeilen der Artikelbeschreibung", Hint: "Ausgeschaltet erscheint nur die erste Zeile."},
	optPaymentTerms:    {Label: "Zahlungsbedingungen"},
	optGiroCode:        {Label: "GiroCode zum Bezahlen", Hint: "Der Kunde scannt den Code mit seiner Banking-App. Dafür muss Ihre IBAN hinterlegt sein."},
	optCover:           {Label: "Erste Seite als Anschreiben", Hint: "Mit Lieferadresse, Projekt und Zeitraum. Positionen und Summen folgen ab Seite 2."},
	optCategories:      {Label: "Mietgeräte nach Kategorie gliedern", Hint: "Zum Beispiel Tontechnik und Licht. Ausgeschaltet stehen alle unter „Mietgeräte“."},
	optContents:        {Label: "Inhalt von Sets"},
	optWeight:          {Label: "Gewicht und Volumen", Hint: "Im Anschreiben, aus den Maßen der Geräte."},
	optSignature:       {Label: "Unterschriftszeile"},
}

var columnLabels = map[string]string{
	colPosition: "Pos.", colDescription: "Artikel", colSerial: "Seriennummer", colQuantity: "Menge", colUnit: "Einheit", colDuration: "Dauer", colUnitPrice: "Einzelpreis",
	colDiscount: "Rabatt", colVat: "USt.", colTotal: "Gesamt", colReturned: "Zurück", colDamaged: "Defekt", colOpen: "Offen", colNote: "Bemerkung",
}

var placeholderLabels = []Choice{
	{Key: "firma", Label: "Name Ihrer Firma"}, {Key: "strasse", Label: "Straße Ihrer Firma"}, {Key: "plz", Label: "Postleitzahl Ihrer Firma"}, {Key: "ort", Label: "Ort Ihrer Firma"},
	{Key: "telefon", Label: "Telefon Ihrer Firma"}, {Key: "email", Label: "E-Mail Ihrer Firma"}, {Key: "steuernummer", Label: "Ihre Steuernummer"}, {Key: "ustid", Label: "Ihre USt-IdNr."},
	{Key: "handelsregister", Label: "Handelsregister"}, {Key: "geschaeftsfuehrung", Label: "Geschäftsführung"}, {Key: "kontoinhaber", Label: "Kontoinhaber"},
	{Key: "iban", Label: "IBAN"}, {Key: "bic", Label: "BIC"}, {Key: "bank", Label: "Name der Bank"},
	{Key: "belegnummer", Label: "Nummer dieses Belegs"}, {Key: "rechnungsnummer", Label: "Rechnungsnummer"}, {Key: "angebotsnummer", Label: "Angebotsnummer"},
	{Key: "datum", Label: "Belegdatum"}, {Key: "leistungsdatum", Label: "Leistungsdatum"}, {Key: "faellig", Label: "Fällig bis"}, {Key: "gueltig_bis", Label: "Gültig bis"},
	{Key: "betrag", Label: "Gesamtbetrag"}, {Key: "kunde", Label: "Name des Kunden"}, {Key: "kundennummer", Label: "Kundennummer"},
	{Key: "projekt", Label: "Projektname"}, {Key: "projektnummer", Label: "Projektnummer"}, {Key: "mietbeginn", Label: "Beginn der Miete"}, {Key: "mietende", Label: "Ende der Miete"},
	{Key: "ansprechpartner", Label: "Ansprechpartner"},
}

func invoiceLike(kind string) bool {
	return kind == domain.LayoutInvoice || kind == domain.LayoutPartialInvoice || kind == domain.LayoutCreditNote
}

func priced(kind string) bool {
	return invoiceLike(kind) || kind == domain.LayoutQuote || kind == domain.LayoutOrderConfirmation
}

// itemized sind alle Belege mit einer Positionstabelle.
func itemized(kind string) bool { return kind != domain.LayoutDunning && kind != domain.LayoutDeposit }

// optionKeys sind die möglichen Angaben einer Belegart in Anzeigereihenfolge.
func optionKeys(kind string) []string {
	keys := []string{optSenderLine, optPageNumbers, optFoldingMarks, optContactPerson, optCustomerNumber, optProject, optRentalPeriod, optDeliveryAddress}
	if itemized(kind) {
		keys = append(keys, optItemDetails)
	}
	if priced(kind) {
		keys = append(keys, optCategories, optContents)
	}
	switch kind {
	case domain.LayoutInvoice, domain.LayoutPartialInvoice:
		keys = append(keys, optPaymentTerms, optGiroCode)
	case domain.LayoutDunning:
		keys = append(keys, optGiroCode)
	case domain.LayoutQuote, domain.LayoutOrderConfirmation:
		keys = append(keys, optPaymentTerms, optSignature, optCover, optWeight)
	case domain.LayoutDeliveryNote, domain.LayoutReturnNote, domain.LayoutDeposit:
		keys = append(keys, optSignature)
	}
	return keys
}

// requiredColumn begründet, warum eine Spalte sichtbar bleiben muss.
func requiredColumn(kind, column string) string {
	switch {
	case column != colDescription && column != colQuantity && column != colTotal:
		return ""
	case invoiceLike(kind):
		return reasonInvoice
	case column == colTotal:
		return ""
	}
	return reasonContent
}

func alwaysShown(kind string) []Choice {
	always := []Choice{{Key: "recipient", Label: "Name und Anschrift des Kunden im Adressfenster", Reason: reasonLetter}}
	switch {
	case invoiceLike(kind):
		always = append(always,
			Choice{Key: "number", Label: "Rechnungsnummer und Rechnungsdatum", Reason: reasonInvoice},
			Choice{Key: "performance", Label: "Leistungsdatum", Reason: reasonInvoice},
			Choice{Key: "totals", Label: "Nettobetrag, Steuersätze, Steuerbeträge und Gesamtbetrag", Reason: reasonInvoice},
			Choice{Key: "discount", Label: "Vereinbarte Rabatte", Reason: reasonInvoice + " Ohne eigene Spalte steht der Rabatt unter dem Artikel."})
		if kind == domain.LayoutCreditNote {
			always = append(always, Choice{Key: "original", Label: "Nummer der stornierten Rechnung", Reason: reasonCorrected})
		}
	case kind == domain.LayoutDunning:
		always = append(always, Choice{Key: "demand", Label: "Rechnungsnummer, offener Betrag, Mahngebühr und Frist", Reason: "Ohne diese Angaben ist die Mahnung unwirksam oder nicht nachvollziehbar."})
	case kind == domain.LayoutDeposit:
		always = append(always, Choice{Key: "demand", Label: "Belegnummer, Beträge und Stand der Kaution", Reason: reasonContent})
	default:
		always = append(always, Choice{Key: "number", Label: "Belegnummer und Datum", Reason: reasonContent})
		if priced(kind) {
			always = append(always, Choice{Key: "totals", Label: "Summen und Umsatzsteuer", Reason: "Der Kunde muss den Endpreis erkennen können."})
		}
	}
	return always
}

// layoutRules baut die Vorgaben für die Oberfläche.
func layoutRules() LayoutRules {
	rules := LayoutRules{Languages: documentLanguages, Wording: wordingView(), Blocks: blockRules, Slots: slotLabels, Fonts: fontChoices(), Placeholders: placeholderLabels, Positions: textPositions,
		MaxTexts: maxLayoutTexts, MaxText: maxLayoutText, MaxFooter: maxFooterText}
	for _, kind := range domain.LayoutTypes {
		rule := DocumentRule{Choice: Choice{Key: kind, Label: layoutLabels[kind]}, Columns: []Choice{}, Always: alwaysShown(kind)}
		for _, column := range defaultColumns(kind) {
			rule.Columns = append(rule.Columns, Choice{Key: column.Key, Label: columnLabels[column.Key], Reason: requiredColumn(kind, column.Key)})
		}
		for _, key := range optionKeys(kind) {
			choice := optionLabels[key]
			choice.Key = key
			rule.Options = append(rule.Options, choice)
		}
		rules.Documents = append(rules.Documents, rule)
	}
	return rules
}
