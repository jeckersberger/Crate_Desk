package einvoice

func (r *reader) ubl(root *node) *Document {
	credit := root.name == "CreditNote"
	typeName, lineName, quantityName := "InvoiceTypeCode", "InvoiceLine", "InvoicedQuantity"
	if credit {
		typeName, lineName, quantityName = "CreditNoteTypeCode", "CreditNoteLine", "CreditedQuantity"
	}
	d := &Document{
		Syntax: "UBL", Guideline: root.get("CustomizationID"), Number: root.get("ID"), TypeCode: root.get(typeName),
		IssueDate: r.date("Rechnungsdatum", root.get("IssueDate")), DueDate: r.date("Fälligkeit", root.get("DueDate")),
		DeliveryDate: r.date("Leistungsdatum", root.get("Delivery/ActualDeliveryDate")), Currency: root.get("DocumentCurrencyCode"),
		BuyerReference: root.get("BuyerReference"), OrderReference: root.get("OrderReference/ID"),
		Notes: texts(root.all("Note")), Terms: root.get("PaymentTerms/Note"),
		Seller: ublParty(root.first("AccountingSupplierParty/Party")), Buyer: ublParty(root.first("AccountingCustomerParty/Party")),
		Preceding: []Reference{}, Lines: []Line{}, Taxes: []Tax{}, Attachments: []string{},
		Allowances: r.ublAllowances(root.all("AllowanceCharge")),
	}
	if d.DueDate == "" {
		d.DueDate = r.date("Fälligkeit", root.get("PaymentMeans/PaymentDueDate"))
	}
	for _, entry := range root.all("BillingReference/InvoiceDocumentReference") {
		d.Preceding = append(d.Preceding, Reference{entry.get("ID"), r.date("Datum der Bezugsrechnung", entry.get("IssueDate"))})
	}
	for _, entry := range root.all("AdditionalDocumentReference") {
		if name := joined(" – ", entry.get("ID"), entry.get("DocumentDescription")); name != "" {
			d.Attachments = append(d.Attachments, name)
		}
	}
	if means := root.first("PaymentMeans"); means != nil {
		d.Payment = Payment{
			Code: means.get("PaymentMeansCode"), Reference: means.get("PaymentID"), IBAN: means.get("PayeeFinancialAccount/ID"),
			AccountName: means.get("PayeeFinancialAccount/Name"), BIC: means.get("PayeeFinancialAccount/FinancialInstitutionBranch/ID"),
		}
	}
	for _, total := range root.all("TaxTotal") {
		sum := total.first("TaxAmount")
		if unit := sum.attr("currencyID"); sum == nil || unit != "" && unit != d.Currency {
			continue
		}
		d.Totals.Vat = r.cents("Steuersumme", sum.text)
		for _, tax := range total.all("TaxSubtotal") {
			d.Taxes = append(d.Taxes, Tax{
				Category: tax.get("TaxCategory/ID"), Rate: r.cents("Steuersatz", tax.get("TaxCategory/Percent")), Basis: r.cents("Nettobetrag", tax.get("TaxableAmount")),
				Amount: r.cents("Steuerbetrag", tax.get("TaxAmount")), Reason: tax.get("TaxCategory/TaxExemptionReason"), ReasonCode: tax.get("TaxCategory/TaxExemptionReasonCode"),
			})
		}
	}
	for _, line := range root.all(lineName) {
		d.Lines = append(d.Lines, r.ublLine(line, quantityName))
	}
	if sums := root.first("LegalMonetaryTotal"); sums != nil {
		amount := func(name string) int64 { return r.cents("Belegsumme", sums.get(name)) }
		d.Totals.Lines, d.Totals.Net, d.Totals.Gross = amount("LineExtensionAmount"), amount("TaxExclusiveAmount"), amount("TaxInclusiveAmount")
		d.Totals.Allowances, d.Totals.Charges, d.Totals.Prepaid = amount("AllowanceTotalAmount"), amount("ChargeTotalAmount"), amount("PrepaidAmount")
		d.Totals.Rounding, d.Totals.Payable = amount("PayableRoundingAmount"), amount("PayableAmount")
	}
	return d
}

func (r *reader) ublLine(line *node, quantityName string) Line {
	quantity := line.first(quantityName)
	result := Line{
		ID: line.get("ID"), Name: line.get("Item/Name"), Description: line.get("Item/Description"), UnitCode: quantity.attr("unitCode"),
		UnitPrice: r.number("Einzelpreis", line.get("Price/PriceAmount")), Net: r.cents("Positionsbetrag", line.get("LineExtensionAmount")),
		Category: line.get("Item/ClassifiedTaxCategory/ID"), Rate: r.cents("Steuersatz", line.get("Item/ClassifiedTaxCategory/Percent")),
		Allowances: r.ublAllowances(line.all("AllowanceCharge")),
	}
	if quantity != nil {
		result.Quantity = r.number("Menge", quantity.text)
	}
	return result
}

func (r *reader) ublAllowances(nodes []*node) []Allowance {
	result := []Allowance{}
	for _, entry := range nodes {
		result = append(result, Allowance{
			Charge: entry.get("ChargeIndicator") == "true", Percent: r.cents("Rabatt", entry.get("MultiplierFactorNumeric")),
			Base: r.cents("Rabatt", entry.get("BaseAmount")), Amount: r.cents("Rabatt", entry.get("Amount")), Reason: entry.get("AllowanceChargeReason"),
			Category: entry.get("TaxCategory/ID"), Rate: r.cents("Steuersatz", entry.get("TaxCategory/Percent")),
		})
	}
	return result
}

func ublParty(party *node) Party {
	if party == nil {
		return Party{}
	}
	name := party.get("PartyLegalEntity/RegistrationName")
	if name == "" {
		name = party.get("PartyName/Name")
	}
	result := Party{
		ID: party.get("PartyIdentification/ID"), Name: name, LegalID: party.get("PartyLegalEntity/CompanyID"), LegalInfo: party.get("PartyLegalEntity/CompanyLegalForm"),
		Street: party.get("PostalAddress/StreetName"), Extra: joined(", ", party.get("PostalAddress/AdditionalStreetName"), party.get("PostalAddress/AddressLine/Line")),
		Zip: party.get("PostalAddress/PostalZone"), City: party.get("PostalAddress/CityName"), Country: party.get("PostalAddress/Country/IdentificationCode"),
		ContactName: party.get("Contact/Name"), ContactPhone: party.get("Contact/Telephone"), ContactEmail: party.get("Contact/ElectronicMail"),
		Address: party.get("EndpointID"), AddressScheme: party.first("EndpointID").attr("schemeID"),
	}
	for _, scheme := range party.all("PartyTaxScheme") {
		if scheme.get("TaxScheme/ID") == "VAT" {
			result.VatID = scheme.get("CompanyID")
		} else {
			result.TaxNumber = scheme.get("CompanyID")
		}
	}
	return result
}
