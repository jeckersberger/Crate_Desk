package application

import (
	"time"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Beispieldaten für die Vorschau. Kunde, Projekt und Geräte sind frei erfunden.
const (
	sampleCustomer = "Musterkunde GmbH"
	sampleAddress  = "z. Hd. Erika Muster\nBeispielstraße 12\n12345 Musterstadt"
)

func sampleDay(offset int) string {
	return time.Now().In(berlin).AddDate(0, 0, offset).Format(isoDate)
}

func sampleNumber(prefix, number string) string {
	return prefix + "-" + sampleDay(0)[:4] + "-" + number
}

func sampleContext(author *domain.Contact) domain.LayoutContext {
	return domain.LayoutContext{CustomerNumber: "K-1001", ProjectName: "Sommerfest", ProjectNumber: sampleNumber("P", "017"), RentalStart: sampleDay(-3), RentalEnd: sampleDay(-1),
		DeliveryAddress: "Stadthalle\nAm Festplatz 1\n12345 Musterstadt", Author: author,
		WeightGrams: 128_500, VolumeLitres: 1240, WeightComplete: true, VolumeComplete: true}
}

func days(rate int64, category string) domain.Usage {
	return domain.Usage{Section: domain.SectionRental, Category: category, Duration: domain.Whole(3), DurationUnit: "Tage", DurationRate: rate}
}

func sampleItems(w wording) []domain.InvoiceItem {
	speakers := days(1500, w.say("Tontechnik"))
	speakers.Contents = w.say("1 × Stativ\n1 × Netzkabel 10 m")
	return []domain.InvoiceItem{
		{Usage: speakers, Description: w.say("Aktivlautsprecher 12 Zoll"), Quantity: domain.Whole(4), Unit: "Set", UnitPrice: 4500, VatRate: 1900},
		{Usage: days(0, w.say("Tontechnik")), Description: w.say("Digitalmischpult, 32 Kanäle"), Quantity: domain.Whole(1), Unit: "Stück", UnitPrice: 18000, VatRate: 1900, DiscountPct: 1000},
		{Usage: days(1250, w.say("Lichttechnik")), Description: w.say("LED-Scheinwerfer"), Quantity: domain.Whole(12), Unit: "Stück", UnitPrice: 3750, VatRate: 1900},
		{Usage: domain.Usage{Section: domain.SectionConsumable}, Description: w.say("Gewebeband, schwarz"), Quantity: domain.Whole(3), Unit: "Stück", UnitPrice: 990, VatRate: 1900},
		{Usage: domain.Usage{Section: domain.SectionStaff, Duration: domain.Whole(8), DurationUnit: "Stunden", DurationRate: 4800}, Description: w.say("Tontechnik, Auf- und Abbau"), Quantity: domain.Whole(2), Unit: "Personen", UnitPrice: 38400, VatRate: 1900},
		{Description: w.say("Bedienungsanleitung, gedruckt"), Quantity: domain.Whole(1), Unit: "Stück", UnitPrice: 990, VatRate: 700},
	}
}

func exampleInvoice(w wording, invoiceType string, small bool) (*domain.Invoice, []*domain.InvoiceItem) {
	percentage := 50
	now := time.Now()
	inv := &domain.Invoice{InvoiceType: invoiceType, InvoiceNumber: sampleNumber("RE", "00042"), Status: domain.StatusFinalized, CustomerName: sampleCustomer, CustomerAddress: sampleAddress,
		InvoiceDate: Today(), PerformanceDate: sampleDay(-1), DueDate: sampleDay(14), Kleinunternehmer: small, CreatedAt: now, FinalizedAt: &now,
		EInvoiceData: domain.EInvoiceData{Language: w.code}}
	if invoiceType == domain.InvoiceTypePartial {
		inv.InvoiceNumber, inv.PartialPercentage = sampleNumber("TR", "00007"), &percentage
	}
	if invoiceType == domain.InvoiceTypeReversal {
		inv.InvoiceNumber, inv.DueDate, inv.CancellationReason = sampleNumber("ST", "00003"), "", w.say("Beispiel für eine Stornierung")
	}
	items := make([]*domain.InvoiceItem, 0, 5)
	for _, item := range sampleItems(w) {
		if invoiceType == domain.InvoiceTypeReversal {
			item.Quantity = item.Quantity.Negated()
		}
		items = append(items, &item)
	}
	totals := domain.InvoiceTotals(inv, items)
	inv.TotalNet, inv.TotalVat, inv.TotalGross = totals.Net, totals.Vat, totals.Gross
	return inv, items
}

func exampleQuote(w wording, small bool) (*domain.Quote, []*domain.QuoteItem) {
	q := &domain.Quote{QuoteNumber: sampleNumber("AN", "00015"), Status: domain.QuoteStatusSent, CustomerName: sampleCustomer, CustomerAddress: sampleAddress, Subject: w.say("Veranstaltungstechnik für das Sommerfest"),
		IntroText: defaultIntro, OutroText: defaultOutro, QuoteDate: Today(), ValidUntil: sampleDay(30), PaymentTermsDays: 14,
		Kleinunternehmer: small, CreatedAt: time.Now(), Language: w.code}
	items := make([]*domain.QuoteItem, 0, 5)
	for _, item := range sampleItems(w) {
		items = append(items, &domain.QuoteItem{Usage: item.Usage, Description: item.Description, Quantity: item.Quantity, Unit: item.Unit, UnitPrice: item.UnitPrice, VatRate: item.VatRate, DiscountPct: item.DiscountPct})
	}
	totals := domain.QuoteTotals(q, items)
	q.TotalNet, q.TotalVat, q.TotalGross = totals.Net, totals.Vat, totals.Gross
	return q, items
}

func sampleDevices(w wording) []Device {
	return []Device{
		{Name: w.say("Aktivlautsprecher 12 Zoll"), Serial: "SN-10021", Planned: 1, Issued: 1, Intact: 1},
		{Name: w.say("Aktivlautsprecher 12 Zoll"), Serial: "SN-10022", Planned: 1, Issued: 1, Damaged: 1, Note: w.say("Griff locker")},
		{Name: w.say("Digitalmischpult, 32 Kanäle"), Serial: "SN-77310", Planned: 1, Issued: 1, Intact: 1},
		{Name: w.say("LED-Scheinwerfer"), Planned: 12, Issued: 12, Intact: 10, Open: 2},
		{Name: w.say("Netzkabel 10 m"), Planned: 20, Issued: 20, Intact: 20},
	}
}

// sampleSheet baut den Beispielbeleg einer Belegart.
func sampleSheet(kind, language string, company domain.Issuer) *sheet {
	w := inLanguage(language)
	switch kind {
	case domain.LayoutQuote:
		q, items := exampleQuote(w, company.SmallBusiness)
		return quoteSheet(QuotePDFData{Quote: q, Items: items, Company: company})
	case domain.LayoutOrderConfirmation:
		q, items := exampleQuote(w, company.SmallBusiness)
		return confirmationSheet(documentHead{Number: sampleNumber("AB", "00012"), Date: Today()}, q, items)
	case domain.LayoutDeliveryNote, domain.LayoutReturnNote:
		number := map[string]string{domain.LayoutDeliveryNote: sampleNumber("LS", "00031"), domain.LayoutReturnNote: sampleNumber("RS", "00029")}[kind]
		return deviceSheet(kind, documentHead{Number: number, Date: Today(), Customer: sampleCustomer, Address: sampleAddress, words: w}, sampleDevices(w))
	case domain.LayoutDeposit:
		deposit := exampleDeposit(w)
		return depositSheet(documentHead{Number: sampleNumber("KQ", "00007"), Date: Today()}, deposit, deposit.Movements)
	case domain.LayoutDunning:
		inv, _ := exampleInvoice(w, domain.InvoiceTypeInvoice, company.SmallBusiness)
		inv.InvoiceDate, inv.DueDate = sampleDay(-40), sampleDay(-26)
		return dunningSheet(DunningPDFData{Invoice: inv, Entry: &domain.DunningEntry{Level: domain.DunningLevelDunning1, FeeCents: 500}, Company: company, Date: Today()})
	}
	invoiceType := map[string]string{domain.LayoutPartialInvoice: domain.InvoiceTypePartial, domain.LayoutCreditNote: domain.InvoiceTypeReversal}[kind]
	inv, items := exampleInvoice(w, firstNonEmpty(invoiceType, domain.InvoiceTypeInvoice), company.SmallBusiness)
	data := InvoicePDFData{Invoice: inv, Items: items, Company: company}
	if kind == domain.LayoutCreditNote {
		data.OriginalNumber = sampleNumber("RE", "00041")
	}
	return invoiceSheet(data)
}
