package einvoice

import (
	"bytes"
	"encoding/xml"
	"strings"
)

// xmlWriter schreibt eingerücktes XML. Leere Werte und leere Gruppen entfallen,
// weil EN 16931 keine leeren Elemente zulässt.
type xmlWriter struct {
	buffer bytes.Buffer
	depth  int
}

func (w *xmlWriter) indent() {
	w.buffer.WriteByte('\n')
	w.buffer.WriteString(strings.Repeat("  ", w.depth))
}

func (w *xmlWriter) open(tag string) {
	w.indent()
	w.buffer.WriteString("<" + tag + ">")
	w.depth++
}

func (w *xmlWriter) group(name string, fill func()) {
	start := w.buffer.Len()
	w.open(name)
	inner := w.buffer.Len()
	fill()
	w.depth--
	if w.buffer.Len() == inner {
		w.buffer.Truncate(start)
		return
	}
	w.indent()
	tag, _, _ := strings.Cut(name, " ")
	w.buffer.WriteString("</" + tag + ">")
}

func escape(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}

// leaf schreibt ein Element mit Text und Attributen (Name, Wert, …).
func (w *xmlWriter) leaf(name, value string, attributes ...string) {
	if value = strings.TrimSpace(value); value == "" {
		return
	}
	w.indent()
	w.buffer.WriteString("<" + name)
	for i := 0; i+1 < len(attributes); i += 2 {
		w.buffer.WriteString(" " + attributes[i] + `="` + escape(attributes[i+1]) + `"`)
	}
	w.buffer.WriteString(">" + escape(value) + "</" + name + ">")
}

// terms schreibt die Zahlungsbedingungen. Endet der Text mit einem Zeilenumbruch, bleibt er
// stehen: Die XRechnung verlangt ihn nach jeder Skonto-Zeile (BR-DE-18).
func (w *xmlWriter) terms(value string) {
	text := strings.TrimSpace(value)
	if text == "" || !strings.HasSuffix(value, "\n") {
		w.leaf("ram:Description", text)
		return
	}
	w.indent()
	w.buffer.WriteString("<ram:Description>" + escape(text) + "\n</ram:Description>")
}

func (w *xmlWriter) amount(name string, cents int64, attributes ...string) {
	w.leaf(name, Decimal(cents), attributes...)
}

func (w *xmlWriter) date(name, value string) {
	if value != "" {
		w.group(name, func() { w.leaf("udt:DateTimeString", strings.ReplaceAll(value, "-", ""), "format", "102") })
	}
}

// Marshal schreibt die Rechnung als UN/CEFACT CII nach EN 16931.
func Marshal(d *Document) []byte {
	w := &xmlWriter{}
	w.buffer.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	w.group(`rsm:CrossIndustryInvoice xmlns:rsm="`+nsCII+`" xmlns:ram="`+nsRAM+`" xmlns:qdt="urn:un:unece:uncefact:data:standard:QualifiedDataType:100" xmlns:udt="urn:un:unece:uncefact:data:standard:UnqualifiedDataType:100"`, func() {
		w.group("rsm:ExchangedDocumentContext", func() {
			w.group("ram:BusinessProcessSpecifiedDocumentContextParameter", func() { w.leaf("ram:ID", businessProcess) })
			guideline := guidelineEN16931
			if d.Format == FormatXRechnung {
				guideline = guidelineXRechnung
			}
			w.group("ram:GuidelineSpecifiedDocumentContextParameter", func() { w.leaf("ram:ID", guideline) })
		})
		w.group("rsm:ExchangedDocument", func() {
			w.leaf("ram:ID", d.Number)
			w.leaf("ram:TypeCode", d.TypeCode)
			w.date("ram:IssueDateTime", d.IssueDate)
			for _, note := range d.Notes {
				w.group("ram:IncludedNote", func() { w.leaf("ram:Content", note) })
			}
		})
		w.group("rsm:SupplyChainTradeTransaction", func() {
			for _, line := range d.Lines {
				w.line(line)
			}
			w.agreement(d)
			// Die Gruppe ist Pflicht, auch wenn kein Leistungsdatum angegeben ist.
			w.open("ram:ApplicableHeaderTradeDelivery")
			for _, tax := range d.Taxes {
				if tax.Category == TaxIntraCommunity {
					w.group("ram:ShipToTradeParty", func() { w.address(d.Buyer) }) // BR-IC-12
				}
			}
			w.group("ram:ActualDeliverySupplyChainEvent", func() { w.date("ram:OccurrenceDateTime", d.DeliveryDate) })
			w.depth--
			w.indent()
			w.buffer.WriteString("</ram:ApplicableHeaderTradeDelivery>")
			w.settlement(d)
		})
	})
	w.buffer.WriteByte('\n')
	return w.buffer.Bytes()
}

func (w *xmlWriter) line(line Line) {
	w.group("ram:IncludedSupplyChainTradeLineItem", func() {
		w.group("ram:AssociatedDocumentLineDocument", func() { w.leaf("ram:LineID", line.ID) })
		w.group("ram:SpecifiedTradeProduct", func() {
			w.leaf("ram:Name", line.Name)
			w.leaf("ram:Description", line.Description)
		})
		w.group("ram:SpecifiedLineTradeAgreement", func() {
			w.group("ram:NetPriceProductTradePrice", func() { w.leaf("ram:ChargeAmount", line.UnitPrice) })
		})
		w.group("ram:SpecifiedLineTradeDelivery", func() { w.leaf("ram:BilledQuantity", line.Quantity, "unitCode", line.UnitCode) })
		w.group("ram:SpecifiedLineTradeSettlement", func() {
			w.group("ram:ApplicableTradeTax", func() { w.taxCategory(line.Category, line.Rate) })
			for _, allowance := range line.Allowances {
				w.allowance(allowance)
			}
			w.group("ram:SpecifiedTradeSettlementLineMonetarySummation", func() { w.amount("ram:LineTotalAmount", line.Net) })
		})
	})
}

// taxCategory schreibt die Steuerangabe einer Position oder eines Nachlasses. Für
// nicht steuerbare Umsätze (O) verbietet EN 16931 dort den Steuersatz.
func (w *xmlWriter) taxCategory(category string, rate int64) {
	w.leaf("ram:TypeCode", "VAT")
	w.leaf("ram:CategoryCode", category)
	if category != TaxOutsideScope {
		w.amount("ram:RateApplicablePercent", rate)
	}
}

func (w *xmlWriter) allowance(a Allowance) {
	w.group("ram:SpecifiedTradeAllowanceCharge", func() {
		indicator, code := "false", "95" // UNTDID 5189: Rabatt
		if a.Charge {
			indicator, code = "true", ""
		}
		w.group("ram:ChargeIndicator", func() { w.leaf("udt:Indicator", indicator) })
		if a.Percent > 0 {
			w.amount("ram:CalculationPercent", a.Percent)
			w.amount("ram:BasisAmount", a.Base)
		}
		w.amount("ram:ActualAmount", a.Amount)
		w.leaf("ram:ReasonCode", code)
		w.leaf("ram:Reason", a.Reason)
		if a.Category != "" {
			w.group("ram:CategoryTradeTax", func() { w.taxCategory(a.Category, a.Rate) })
		}
	})
}

func (w *xmlWriter) agreement(d *Document) {
	w.group("ram:ApplicableHeaderTradeAgreement", func() {
		w.leaf("ram:BuyerReference", d.BuyerReference)
		w.group("ram:SellerTradeParty", func() { w.party(d.Seller) })
		w.group("ram:BuyerTradeParty", func() { w.party(d.Buyer) })
		w.group("ram:BuyerOrderReferencedDocument", func() { w.leaf("ram:IssuerAssignedID", d.OrderReference) })
	})
}

func (w *xmlWriter) party(p Party) {
	w.leaf("ram:ID", p.ID)
	w.leaf("ram:Name", p.Name)
	w.leaf("ram:Description", p.LegalInfo)
	w.group("ram:SpecifiedLegalOrganization", func() { w.leaf("ram:ID", p.LegalID) })
	w.group("ram:DefinedTradeContact", func() {
		w.leaf("ram:PersonName", p.ContactName)
		w.group("ram:TelephoneUniversalCommunication", func() { w.leaf("ram:CompleteNumber", p.ContactPhone) })
		w.group("ram:EmailURIUniversalCommunication", func() { w.leaf("ram:URIID", p.ContactEmail) })
	})
	w.address(p)
	w.group("ram:URIUniversalCommunication", func() { w.leaf("ram:URIID", p.Address, "schemeID", p.AddressScheme) })
	w.group("ram:SpecifiedTaxRegistration", func() { w.leaf("ram:ID", p.TaxNumber, "schemeID", "FC") })
	w.group("ram:SpecifiedTaxRegistration", func() { w.leaf("ram:ID", p.VatID, "schemeID", "VA") })
}

func (w *xmlWriter) address(p Party) {
	w.group("ram:PostalTradeAddress", func() {
		w.leaf("ram:PostcodeCode", p.Zip)
		w.leaf("ram:LineOne", p.Street)
		w.leaf("ram:LineTwo", p.Extra)
		w.leaf("ram:CityName", p.City)
		w.leaf("ram:CountryID", p.Country)
	})
}

func (w *xmlWriter) settlement(d *Document) {
	w.group("ram:ApplicableHeaderTradeSettlement", func() {
		w.leaf("ram:PaymentReference", d.Payment.Reference)
		w.leaf("ram:InvoiceCurrencyCode", d.Currency)
		w.group("ram:SpecifiedTradeSettlementPaymentMeans", func() {
			w.leaf("ram:TypeCode", d.Payment.Code)
			w.group("ram:PayeePartyCreditorFinancialAccount", func() {
				w.leaf("ram:IBANID", d.Payment.IBAN)
				if d.Payment.IBAN != "" {
					w.leaf("ram:AccountName", d.Payment.AccountName)
				}
			})
			w.group("ram:PayeeSpecifiedCreditorFinancialInstitution", func() { w.leaf("ram:BICID", d.Payment.BIC) })
		})
		for _, tax := range d.Taxes {
			w.group("ram:ApplicableTradeTax", func() {
				w.amount("ram:CalculatedAmount", tax.Amount)
				w.leaf("ram:TypeCode", "VAT")
				w.leaf("ram:ExemptionReason", tax.Reason)
				w.amount("ram:BasisAmount", tax.Basis)
				w.leaf("ram:CategoryCode", tax.Category)
				w.leaf("ram:ExemptionReasonCode", tax.ReasonCode)
				w.amount("ram:RateApplicablePercent", tax.Rate)
			})
		}
		for _, allowance := range d.Allowances {
			w.allowance(allowance)
		}
		w.group("ram:SpecifiedTradePaymentTerms", func() {
			w.terms(d.Terms)
			w.date("ram:DueDateDateTime", d.DueDate)
		})
		w.group("ram:SpecifiedTradeSettlementHeaderMonetarySummation", func() {
			w.amount("ram:LineTotalAmount", d.Totals.Lines)
			w.amount("ram:ChargeTotalAmount", d.Totals.Charges)
			w.amount("ram:AllowanceTotalAmount", d.Totals.Allowances)
			w.amount("ram:TaxBasisTotalAmount", d.Totals.Net)
			w.amount("ram:TaxTotalAmount", d.Totals.Vat, "currencyID", d.Currency)
			w.amount("ram:GrandTotalAmount", d.Totals.Gross)
			w.amount("ram:TotalPrepaidAmount", d.Totals.Prepaid)
			w.amount("ram:DuePayableAmount", d.Totals.Payable)
		})
		for _, reference := range d.Preceding {
			w.group("ram:InvoiceReferencedDocument", func() {
				w.leaf("ram:IssuerAssignedID", reference.Number)
				if reference.Date != "" {
					w.group("ram:FormattedIssueDateTime", func() {
						w.leaf("qdt:DateTimeString", strings.ReplaceAll(reference.Date, "-", ""), "format", "102")
					})
				}
			})
		}
	})
}
