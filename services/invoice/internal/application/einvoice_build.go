package application

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// draftNumber steht in der Vorprüfung anstelle der noch nicht vergebenen Nummer.
const draftNumber = "ENTWURF"

// createEInvoice prüft die Pflichtangaben und schreibt das XML; ohne gewähltes
// Format entsteht keines.
func createEInvoice(inv *domain.Invoice, items []*domain.InvoiceItem, issuer *domain.Issuer, original *domain.Invoice) ([]byte, error) {
	if inv.EInvoiceFormat == "" {
		return nil, nil
	}
	document, missing := buildEInvoice(inv, items, issuer, original)
	if len(missing) > 0 {
		return nil, badRequest("Für die E-Rechnung fehlen Angaben: %s.", strings.Join(missing, "; "))
	}
	return einvoice.Marshal(document), nil
}

type eInvoiceBuilder struct {
	inv      *domain.Invoice
	issuer   *domain.Issuer
	document *einvoice.Document
	missing  []string
}

func (b *eInvoiceBuilder) require(ok bool, text string) {
	if !ok {
		b.missing = append(b.missing, text)
	}
}

func (b *eInvoiceBuilder) xrechnung() bool { return b.inv.EInvoiceFormat == einvoice.FormatXRechnung }

// buildEInvoice überträgt die Rechnung nach EN 16931 und nennt fehlende Angaben.
func buildEInvoice(inv *domain.Invoice, items []*domain.InvoiceItem, issuer *domain.Issuer, original *domain.Invoice) (*einvoice.Document, []string) {
	b := &eInvoiceBuilder{inv: inv, issuer: issuer, document: &einvoice.Document{
		Format: inv.EInvoiceFormat, Number: inv.InvoiceNumber, IssueDate: inv.InvoiceDate, DeliveryDate: inv.PerformanceDate,
		Currency: "EUR", OrderReference: inv.PurchaseOrderNumber,
	}}
	d := b.document
	if d.Number == "" {
		d.Number = draftNumber
	}
	if d.DeliveryDate == "" {
		d.DeliveryDate = inv.InvoiceDate
	}
	if original != nil {
		d.Preceding = []einvoice.Reference{{Number: original.InvoiceNumber, Date: original.InvoiceDate}}
	}
	if inv.InvoiceType == domain.InvoiceTypeFinal {
		// Das CII-Schema erlaubt nur einen Bezug in BG-3. Bei mehreren Abschlägen steht dort der
		// letzte; die Bemerkung und die Abzugszeilen nennen alle.
		var numbers []string
		for _, deduction := range inv.Listed() {
			d.Preceding = []einvoice.Reference{{Number: deduction.Number, Date: deduction.Date}}
			numbers = append(numbers, deduction.Number+" vom "+formatDate(deduction.Date))
		}
		if len(numbers) > 1 {
			d.Notes = append(d.Notes, "Abgezogene Belege: "+strings.Join(numbers, ", "))
		}
	}
	b.typeCode(original)
	b.references()
	b.taxes(items)
	b.seller()
	b.buyer()
	b.payment()
	d.Notes = append(d.Notes, inv.Notes)
	if inv.CancellationReason != "" {
		d.Notes = append(d.Notes, "Stornogrund: "+inv.CancellationReason)
	}
	return d, b.missing
}

func (b *eInvoiceBuilder) typeCode(original *domain.Invoice) {
	switch b.inv.InvoiceType {
	case domain.InvoiceTypeCreditNote:
		b.document.TypeCode = einvoice.TypeCreditNote
	case domain.InvoiceTypeReversal:
		// Die Stornorechnung wiederholt alle Positionen mit umgekehrtem Vorzeichen.
		b.document.TypeCode = einvoice.TypeCorrected
		if original != nil && original.InvoiceType == domain.InvoiceTypeCreditNote {
			b.document.TypeCode = einvoice.TypeCreditNote
		}
	case domain.InvoiceTypePartial:
		b.document.TypeCode = einvoice.TypePartial
	case domain.InvoiceTypeAdvance:
		b.document.TypeCode = einvoice.TypePrepayment
		if b.xrechnung() {
			b.document.TypeCode = einvoice.TypePartial // 386 ist nach BR-DE-17 nicht vorgesehen
		}
	default:
		// Auch die Schlussrechnung ist nach UNTDID 1001 eine gewöhnliche Rechnung (380).
		b.document.TypeCode = einvoice.TypeInvoice
	}
}

// references füllt die Käuferreferenz: bei Behörden die Leitweg-ID, sonst die Kundenreferenz.
func (b *eInvoiceBuilder) references() {
	b.document.BuyerReference = b.inv.LeitwegID
	if b.inv.LeitwegID == "" {
		b.document.BuyerReference = b.inv.CustomerReference
	} else if b.inv.CustomerReference != "" {
		b.document.Notes = append(b.document.Notes, "Ihre Referenz: "+b.inv.CustomerReference)
	}
	b.require(!b.xrechnung() || b.document.BuyerReference != "", "Leitweg-ID oder Kundenreferenz (Rechnung)")
}

// taxes überträgt Positionen, Gesamtrabatt, Steueraufschlüsselung und Summen.
func (b *eInvoiceBuilder) taxes(items []*domain.InvoiceItem) {
	d, inv := b.document, b.inv
	sums := map[int64]int64{}
	for i, item := range items {
		rate := item.VatRate
		if inv.TaxFree() {
			rate = 0
		}
		net := domain.Line{Quantity: item.Quantity, UnitPrice: item.UnitPrice, DiscountPct: item.DiscountPct}.LineNet()
		sums[rate] += net
		d.Totals.Lines += net
		unit, known := einvoice.UnitCode(item.Unit)
		b.require(known, fmt.Sprintf("bekannte Einheit statt „%s“ in Position %d", item.Unit, i+1))
		name, description, _ := strings.Cut(wording{}.withDuration(item.Description, item.Usage), "\n")
		line := einvoice.Line{ID: strconv.Itoa(i + 1), Name: name, Description: description, Quantity: item.Quantity.String(),
			UnitCode: unit, UnitPrice: einvoice.Decimal(item.UnitPrice), Category: inv.Treatment(rate).Category, Rate: rate, Net: net}
		if item.DiscountPct > 0 {
			base := domain.Line{Quantity: item.Quantity, UnitPrice: item.UnitPrice}.LineNet()
			line.Allowances = []einvoice.Allowance{{Percent: item.DiscountPct, Base: base, Amount: base - net, Reason: "Rabatt"}}
		}
		d.Lines = append(d.Lines, line)
	}
	b.deductions(len(items))
	service := map[int64]int64{}
	for _, group := range domain.ServiceTotals(inv, items).Groups {
		service[group.Rate] = group.Net
	}
	groups := domain.InvoiceTotals(inv, items).Groups
	for _, group := range groups {
		treatment := inv.Treatment(group.Rate)
		b.checkCategory(group.Rate, treatment, len(groups))
		tax := einvoice.Tax{Category: treatment.Category, Rate: group.Rate, Basis: group.Net, Amount: group.Vat, Reason: treatment.Note, ReasonCode: treatment.ReasonCode}
		if treatment.Category == einvoice.TaxZero {
			// Für den Nullsteuersatz verbietet EN 16931 einen Befreiungsgrund.
			d.Notes = append(d.Notes, tax.Reason)
			tax.Reason = ""
		}
		d.Taxes = append(d.Taxes, tax)
		if amount := sums[group.Rate] - service[group.Rate]; inv.DiscountPct > 0 && (amount != 0 || sums[group.Rate] != 0) {
			d.Totals.Allowances += amount
			d.Allowances = append(d.Allowances, einvoice.Allowance{Percent: inv.DiscountPct, Base: sums[group.Rate], Amount: amount,
				Reason: "Gesamtrabatt", Category: treatment.Category, Rate: group.Rate})
		}
	}
	d.Totals.Net, d.Totals.Vat, d.Totals.Gross, d.Totals.Payable = inv.TotalNet, inv.TotalVat, inv.TotalGross, inv.TotalGross
}

// deductions zieht jeden Abschlag je Steuersatz als Zeile mit der Menge -1 ab; die Belege selbst
// stehen zusätzlich als vorausgegangene Rechnung in BG-3.
//
// Warum nicht BT-113 (bereits gezahlter Betrag)? Die Abschläge wurden mit Umsatzsteuer berechnet.
// BT-113 mindert nur den Zahlbetrag, die Steueraufschlüsselung (BG-23) wiese die volle Steuer ein
// zweites Mal aus. Diese Steuer wäre nach § 14c UStG zusätzlich geschuldet; § 14 Abs. 5 Satz 2 UStG
// verlangt, Teilentgelte und ihre Steuer abzusetzen. Mit Abzugszeilen bleiben alle Rechenregeln der
// EN 16931 erfüllt, und BT-110 enthält nur noch die Steuer auf den Rest.
func (b *eInvoiceBuilder) deductions(position int) {
	d, inv := b.document, b.inv
	unit, _ := einvoice.UnitCode("pauschal")
	for _, deduction := range inv.Listed() {
		for _, group := range deduction.Groups {
			if group.Net == 0 {
				continue
			}
			position++
			quantity, price := "-1", group.Net // der Einzelpreis darf nicht negativ sein (BR-27)
			if group.Net < 0 {
				quantity, price = "1", -group.Net
			}
			d.Totals.Lines -= group.Net
			d.Lines = append(d.Lines, einvoice.Line{ID: strconv.Itoa(position), Name: fmt.Sprintf("Abzug %s %s vom %s", invoiceTitle(deduction.InvoiceType), deduction.Number, formatDate(deduction.Date)),
				Quantity: quantity, UnitCode: unit, UnitPrice: einvoice.Decimal(price), Category: inv.Treatment(group.Rate).Category, Rate: group.Rate, Net: -group.Net})
		}
	}
}

func (b *eInvoiceBuilder) checkCategory(rate int64, treatment domain.TaxTreatment, groups int) {
	if rate > 0 {
		return
	}
	b.require(treatment.Category != "", "Grund für Positionen mit 0 % Umsatzsteuer")
	b.require(treatment.Category != einvoice.TaxExempt || treatment.Note != "", "Text zum Grund der Steuerbefreiung")
	b.require(treatment.Category != einvoice.TaxOutsideScope || groups == 1, "einheitlicher Steuersatz (nicht steuerbare Positionen dürfen nicht mit anderen gemischt werden)")
}

func (b *eInvoiceBuilder) uses(category string) bool {
	for _, tax := range b.document.Taxes {
		if tax.Category == category {
			return true
		}
	}
	return false
}

func (b *eInvoiceBuilder) seller() {
	issuer, outside := b.issuer, b.uses(einvoice.TaxOutsideScope)
	seller := einvoice.Party{
		Name: issuer.Name, Street: issuer.Street, Zip: issuer.Zip, City: issuer.City, Country: einvoice.CountryCode(issuer.Country),
		VatID: einvoice.NormalizeVatID(issuer.VatID), TaxNumber: issuer.TaxNumber,
		LegalInfo:   joinNonEmpty(", ", issuer.TradeRegister, prefixed("Geschäftsführung: ", issuer.ManagingDirector)),
		ContactName: issuer.ContactName, ContactPhone: firstNonEmpty(issuer.ContactPhone, issuer.Phone), ContactEmail: firstNonEmpty(issuer.ContactEmail, issuer.Email),
		Address: issuer.ElectronicAddress, AddressScheme: issuer.ElectronicAddressScheme,
	}
	if seller.Address == "" && issuer.Email != "" {
		seller.Address, seller.AddressScheme = issuer.Email, einvoice.SchemeEmail
	}
	b.require(seller.Country != "", "Land der eigenen Firma (Einstellungen, Firma)")
	b.require(seller.VatID == "" || vatIDPattern.MatchString(seller.VatID), "gültige eigene USt-IdNr. mit Ländervorsatz (Einstellungen, Firma)")
	b.require(seller.Address == "" || einvoice.KnownAddressScheme(seller.AddressScheme), "Kennung der eigenen elektronischen Adresse (Einstellungen, Firma)")
	for _, category := range []string{einvoice.TaxIntraCommunity, einvoice.TaxExport} {
		b.require(!b.uses(category) || seller.VatID != "", "eigene USt-IdNr. (Einstellungen, Firma)")
	}
	if b.xrechnung() {
		b.require(seller.ContactName != "", "Ansprechpartner der eigenen Firma (Einstellungen, Firma)")
		b.require(len(digits.FindAllString(seller.ContactPhone, -1)) >= 3, "Telefonnummer der eigenen Firma (Einstellungen, Firma)")
		b.require(seller.ContactEmail != "", "E-Mail-Adresse der eigenen Firma (Einstellungen, Firma)")
		b.require(seller.Address != "", "elektronische Adresse der eigenen Firma (Einstellungen, Firma)")
	}
	if outside {
		// Bei nicht steuerbaren Umsätzen verbietet BR-O-02 die USt-IdNr.; als allgemeine Kennung bleibt sie erkennbar.
		seller.ID, seller.VatID = firstNonEmpty(seller.VatID, seller.TaxNumber), ""
	} else if seller.VatID == "" {
		seller.ID = seller.TaxNumber
	}
	b.document.Seller = seller
}

var (
	vatIDPattern = regexp.MustCompile(`^[A-Z]{2}[0-9A-Z+*]{2,13}$`)
	digits       = regexp.MustCompile(`[0-9]`)
)

func (b *eInvoiceBuilder) buyer() {
	inv := b.inv
	buyer := einvoice.Party{Name: inv.CustomerName, Street: inv.CustomerStreet, Extra: inv.CustomerAddressExtra, Zip: inv.CustomerZip,
		City: inv.CustomerCity, Country: inv.CustomerCountry, Address: inv.CustomerElectronicAddress, AddressScheme: inv.CustomerElectronicAddressScheme}
	b.require((inv.CustomerStreet != "" || inv.CustomerAddressExtra != "") && inv.CustomerZip != "" && inv.CustomerCity != "" && inv.CustomerCountry != "",
		"vollständige Anschrift des Kunden mit Straße, Postleitzahl, Ort und Land")
	switch {
	case buyer.Address != "":
	case inv.LeitwegID != "":
		buyer.Address, buyer.AddressScheme = inv.LeitwegID, einvoice.SchemeLeitwegID
	case inv.CustomerEmail != "":
		buyer.Address, buyer.AddressScheme = inv.CustomerEmail, einvoice.SchemeEmail
	}
	b.require(!b.xrechnung() || buyer.Address != "", "elektronische Adresse oder E-Mail-Adresse des Kunden")

	vatID := einvoice.NormalizeVatID(inv.CustomerVatID)
	needed := b.uses(einvoice.TaxReverseCharge) || b.uses(einvoice.TaxIntraCommunity)
	switch {
	case vatIDPattern.MatchString(vatID) && !b.uses(einvoice.TaxOutsideScope):
		buyer.VatID = vatID
	case needed:
		b.require(false, "gültige USt-IdNr. des Kunden mit Ländervorsatz")
	case inv.CustomerVatID != "":
		b.document.Notes = append(b.document.Notes, "USt-IdNr. oder Steuernummer des Kunden: "+inv.CustomerVatID)
	}
	b.document.Buyer = buyer
}

// payment beschreibt den Zahlungsweg. Gutschrift und Storno fordern kein Geld an.
func (b *eInvoiceBuilder) payment() {
	d, inv := b.document, b.inv
	d.Terms = joinNonEmpty(" ", paymentTerms(wording{}, inv), discountTerms(wording{}, inv))
	if b.xrechnung() && inv.HasCashDiscount() {
		// BR-DE-18: eigene Zeile in fester Schreibweise, danach muss ein Zeilenumbruch stehen.
		d.Terms += fmt.Sprintf("\n#SKONTO#TAGE=%d#PROZENT=%d.%02d#\n", inv.CashDiscountDays, inv.CashDiscountPct/100, inv.CashDiscountPct%100)
	}
	settled := inv.InvoiceType == domain.InvoiceTypeFinal && inv.TotalGross <= 0
	if inv.InvoiceType == domain.InvoiceTypeCreditNote || inv.InvoiceType == domain.InvoiceTypeReversal || settled {
		d.Payment = einvoice.Payment{Code: einvoice.PayUndefined}
		return
	}
	d.Payment = einvoice.Payment{Code: inv.PaymentMeansCode, Reference: d.Number}
	b.require(inv.DueDate != "" || inv.TotalGross <= 0, "Fälligkeitsdatum")
	d.DueDate = inv.DueDate
	if inv.PaymentMeansCode == einvoice.PaySepaTransfer {
		iban := strings.ToUpper(strings.ReplaceAll(b.issuer.IBAN, " ", ""))
		b.require(einvoice.ValidIBAN(iban), "gültige IBAN der eigenen Firma (Einstellungen, Bankverbindung)")
		d.Payment.IBAN, d.Payment.AccountName = iban, firstNonEmpty(b.issuer.AccountHolder, b.issuer.Name)
		d.Payment.BIC = strings.ReplaceAll(b.issuer.BIC, " ", "")
	}
}

// discountTerms nennt vereinbartes Skonto mit Frist und Beträgen in PDF und XML.
func discountTerms(w wording, inv *domain.Invoice) string {
	discount := inv.CashDiscountOffered()
	if discount == 0 {
		return ""
	}
	return w.sayf("Bei Zahlung bis %s gewähren wir %s Skonto: Abzug %s, Zahlbetrag %s.",
		w.date(inv.CashDiscountUntil()), w.percent(inv.CashDiscountPct), w.money(discount), w.money(inv.TotalGross-discount))
}

// paymentTerms ist der Zahlungshinweis in PDF und XML.
func paymentTerms(w wording, inv *domain.Invoice) string {
	final := inv.InvoiceType == domain.InvoiceTypeFinal
	switch {
	case final && inv.TotalGross == 0:
		return w.say("Die Leistung ist mit den genannten Abschlägen vollständig berechnet. Es bleibt kein Restbetrag.")
	case final && inv.TotalGross < 0:
		return w.say("Die Abschläge waren höher als die Leistung. Der Unterschied wird Ihnen gutgeschrieben.")
	case inv.InvoiceType == domain.InvoiceTypeCreditNote:
		return w.say("Der Gesamtbetrag wird Ihnen gutgeschrieben.")
	case inv.InvoiceType == domain.InvoiceTypeReversal || inv.InvoiceType == domain.InvoiceTypeProforma || inv.TotalGross <= 0 || inv.DueDate == "":
		return ""
	}
	due, amount := w.date(inv.DueDate), w.say("Gesamtbetrag")
	if final {
		amount = w.say("Restbetrag")
	}
	switch inv.PaymentMeansCode {
	case einvoice.PayCash:
		return w.sayf("Bitte zahlen Sie den %s bis zum %s in bar.", amount, due)
	case einvoice.PayOnline:
		return w.sayf("Bitte zahlen Sie den %s bis zum %s über den vereinbarten Online-Zahlungsdienst unter Angabe der Rechnungsnummer.", amount, due)
	case einvoice.PayClearing:
		return w.sayf("Der %s wird zum %s verrechnet.", amount, due)
	default:
		return w.sayf("Bitte überweisen Sie den %s bis zum %s unter Angabe der Rechnungsnummer.", amount, due)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
