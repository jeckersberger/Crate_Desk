package einvoice

func (r *reader) cii(root *node) *Document {
	agreement := root.first("SupplyChainTradeTransaction/ApplicableHeaderTradeAgreement")
	settlement := root.first("SupplyChainTradeTransaction/ApplicableHeaderTradeSettlement")
	if agreement == nil || settlement == nil {
		return &Document{}
	}
	d := &Document{
		Syntax: "CII", Guideline: root.get("ExchangedDocumentContext/GuidelineSpecifiedDocumentContextParameter/ID"),
		Number: root.get("ExchangedDocument/ID"), TypeCode: root.get("ExchangedDocument/TypeCode"),
		IssueDate:    r.date("Rechnungsdatum", root.get("ExchangedDocument/IssueDateTime/DateTimeString")),
		DeliveryDate: r.date("Leistungsdatum", root.get("SupplyChainTradeTransaction/ApplicableHeaderTradeDelivery/ActualDeliverySupplyChainEvent/OccurrenceDateTime/DateTimeString")),
		DueDate:      r.date("Fälligkeit", settlement.get("SpecifiedTradePaymentTerms/DueDateDateTime/DateTimeString")),
		Terms:        settlement.get("SpecifiedTradePaymentTerms/Description"),
		Currency:     settlement.get("InvoiceCurrencyCode"), BuyerReference: agreement.get("BuyerReference"),
		OrderReference: agreement.get("BuyerOrderReferencedDocument/IssuerAssignedID"),
		Notes:          texts(root.all("ExchangedDocument/IncludedNote/Content")),
		Seller:         ciiParty(agreement.first("SellerTradeParty")), Buyer: ciiParty(agreement.first("BuyerTradeParty")),
		Preceding: []Reference{}, Lines: []Line{}, Taxes: []Tax{}, Attachments: []string{},
		Allowances: r.ciiAllowances(settlement.all("SpecifiedTradeAllowanceCharge")),
	}
	for _, entry := range settlement.all("InvoiceReferencedDocument") {
		d.Preceding = append(d.Preceding, Reference{entry.get("IssuerAssignedID"), r.date("Datum der Bezugsrechnung", entry.get("FormattedIssueDateTime/DateTimeString"))})
	}
	for _, entry := range agreement.all("AdditionalReferencedDocument") {
		if name := joined(" – ", entry.get("IssuerAssignedID"), entry.get("Name")); name != "" {
			d.Attachments = append(d.Attachments, name)
		}
	}
	if means := settlement.first("SpecifiedTradeSettlementPaymentMeans"); means != nil {
		d.Payment = Payment{
			Code: means.get("TypeCode"), IBAN: means.get("PayeePartyCreditorFinancialAccount/IBANID"),
			AccountName: means.get("PayeePartyCreditorFinancialAccount/AccountName"), BIC: means.get("PayeeSpecifiedCreditorFinancialInstitution/BICID"),
		}
	}
	d.Payment.Reference = settlement.get("PaymentReference")
	for _, tax := range settlement.all("ApplicableTradeTax") {
		d.Taxes = append(d.Taxes, Tax{
			Category: tax.get("CategoryCode"), Rate: r.cents("Steuersatz", tax.get("RateApplicablePercent")), Basis: r.cents("Nettobetrag", tax.get("BasisAmount")),
			Amount: r.cents("Steuerbetrag", tax.get("CalculatedAmount")), Reason: tax.get("ExemptionReason"), ReasonCode: tax.get("ExemptionReasonCode"),
		})
	}
	for _, line := range root.all("SupplyChainTradeTransaction/IncludedSupplyChainTradeLineItem") {
		d.Lines = append(d.Lines, r.ciiLine(line))
	}
	d.Totals = r.ciiTotals(settlement.first("SpecifiedTradeSettlementHeaderMonetarySummation"), d.Currency)
	return d
}

func (r *reader) ciiTotals(sums *node, currency string) Totals {
	if sums == nil {
		return Totals{}
	}
	amount := func(name string) int64 { return r.cents("Belegsumme", sums.get(name)) }
	totals := Totals{
		Lines: amount("LineTotalAmount"), Charges: amount("ChargeTotalAmount"), Allowances: amount("AllowanceTotalAmount"), Net: amount("TaxBasisTotalAmount"),
		Gross: amount("GrandTotalAmount"), Prepaid: amount("TotalPrepaidAmount"), Rounding: amount("RoundingAmount"), Payable: amount("DuePayableAmount"),
	}
	// Bei einer zweiten Steuersumme in anderer Währung zählt die in Rechnungswährung.
	for _, tax := range sums.all("TaxTotalAmount") {
		if unit := tax.attr("currencyID"); unit == "" || unit == currency {
			totals.Vat = r.cents("Steuersumme", tax.text)
			break
		}
	}
	return totals
}

func (r *reader) ciiLine(line *node) Line {
	settlement := line.first("SpecifiedLineTradeSettlement")
	quantity := line.first("SpecifiedLineTradeDelivery/BilledQuantity")
	result := Line{
		ID: line.get("AssociatedDocumentLineDocument/LineID"), Name: line.get("SpecifiedTradeProduct/Name"), Description: line.get("SpecifiedTradeProduct/Description"),
		UnitCode:  quantity.attr("unitCode"),
		UnitPrice: r.number("Einzelpreis", line.get("SpecifiedLineTradeAgreement/NetPriceProductTradePrice/ChargeAmount")), Allowances: []Allowance{},
	}
	if quantity != nil {
		result.Quantity = r.number("Menge", quantity.text)
	}
	if settlement != nil {
		result.Category = settlement.get("ApplicableTradeTax/CategoryCode")
		result.Rate = r.cents("Steuersatz", settlement.get("ApplicableTradeTax/RateApplicablePercent"))
		result.Net = r.cents("Positionsbetrag", settlement.get("SpecifiedTradeSettlementLineMonetarySummation/LineTotalAmount"))
		result.Allowances = r.ciiAllowances(settlement.all("SpecifiedTradeAllowanceCharge"))
	}
	return result
}

func (r *reader) ciiAllowances(nodes []*node) []Allowance {
	result := []Allowance{}
	for _, entry := range nodes {
		result = append(result, Allowance{
			Charge: entry.get("ChargeIndicator/Indicator") == "true", Percent: r.cents("Rabatt", entry.get("CalculationPercent")),
			Base: r.cents("Rabatt", entry.get("BasisAmount")), Amount: r.cents("Rabatt", entry.get("ActualAmount")), Reason: entry.get("Reason"),
			Category: entry.get("CategoryTradeTax/CategoryCode"), Rate: r.cents("Steuersatz", entry.get("CategoryTradeTax/RateApplicablePercent")),
		})
	}
	return result
}

func ciiParty(party *node) Party {
	if party == nil {
		return Party{}
	}
	id := party.get("GlobalID")
	if id == "" {
		id = party.get("ID")
	}
	result := Party{
		ID: id, Name: party.get("Name"), LegalID: party.get("SpecifiedLegalOrganization/ID"), LegalInfo: party.get("Description"),
		Street: party.get("PostalTradeAddress/LineOne"), Extra: joined(", ", party.get("PostalTradeAddress/LineTwo"), party.get("PostalTradeAddress/LineThree")),
		Zip: party.get("PostalTradeAddress/PostcodeCode"), City: party.get("PostalTradeAddress/CityName"), Country: party.get("PostalTradeAddress/CountryID"),
		ContactName:  joined(", ", party.get("DefinedTradeContact/PersonName"), party.get("DefinedTradeContact/DepartmentName")),
		ContactPhone: party.get("DefinedTradeContact/TelephoneUniversalCommunication/CompleteNumber"),
		ContactEmail: party.get("DefinedTradeContact/EmailURIUniversalCommunication/URIID"),
		Address:      party.get("URIUniversalCommunication/URIID"), AddressScheme: party.first("URIUniversalCommunication/URIID").attr("schemeID"),
	}
	for _, registration := range party.all("SpecifiedTaxRegistration/ID") {
		if registration.attr("schemeID") == "VA" {
			result.VatID = registration.text
		} else {
			result.TaxNumber = registration.text
		}
	}
	return result
}
