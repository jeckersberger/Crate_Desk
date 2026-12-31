package application

import (
	"fmt"
	"io"
	"strings"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// InvoicePDFData enthält alle Angaben für ein Rechnungs-PDF.
type InvoicePDFData struct {
	Invoice        *domain.Invoice
	Items          []*domain.InvoiceItem
	Company        domain.Issuer
	OriginalNumber string // bei Storno und Gutschrift die korrigierte Rechnung
	OriginalDate   string
	Pages          int // nur für ZUGFeRD: Seitenzahl aus dem vorigen Durchlauf
}

// QuotePDFData enthält alle Angaben für ein Angebots-PDF.
type QuotePDFData struct {
	Quote   *domain.Quote
	Items   []*domain.QuoteItem
	Company domain.Issuer
}

// DunningPDFData enthält alle Angaben für ein Mahnschreiben.
type DunningPDFData struct {
	Invoice *domain.Invoice
	Entry   *domain.DunningEntry
	Company domain.Issuer
	Date    string
}

func (d InvoicePDFData) reversedNumber() string {
	if d.Invoice.InvoiceType != domain.InvoiceTypeReversal {
		return ""
	}
	return d.OriginalNumber
}

// creditedInvoice nennt Nummer und Datum der korrigierten Rechnung (§ 31 Abs. 5 UStDV).
func (d InvoicePDFData) creditedInvoice(w wording) string {
	if d.Invoice.InvoiceType != domain.InvoiceTypeCreditNote || d.OriginalNumber == "" {
		return ""
	}
	return w.sayf("%s vom %s", d.OriginalNumber, w.date(d.OriginalDate))
}

func invoiceTitle(invoiceType string) string {
	switch invoiceType {
	case domain.InvoiceTypeCreditNote:
		return "Gutschrift"
	case domain.InvoiceTypeReversal:
		return "Stornorechnung"
	case domain.InvoiceTypeProforma:
		return "Proforma-Rechnung"
	case domain.InvoiceTypePartial:
		return "Teilrechnung"
	case domain.InvoiceTypeAdvance:
		return "Abschlagsrechnung"
	case domain.InvoiceTypeFinal:
		return "Schlussrechnung"
	default:
		return "Rechnung"
	}
}

func dunningTitle(level string) string {
	switch level {
	case domain.DunningLevelDunning1:
		return "1. Mahnung"
	case domain.DunningLevelDunning2:
		return "2. Mahnung"
	case domain.DunningLevelDunning3:
		return "3. Mahnung"
	default:
		return "Zahlungserinnerung"
	}
}

// GenerateInvoicePDF schreibt die Rechnung als PDF. Zahlungsstand und Status
// stehen bewusst nicht darauf, damit das Dokument nach dem Abschluss gleich bleibt.
func GenerateInvoicePDF(w io.Writer, data InvoicePDFData) error {
	_, err := generateInvoice(w, data)
	return err
}

// generateInvoice meldet zusätzlich die Seitenzahl.
func generateInvoice(w io.Writer, data InvoicePDFData) (int, error) {
	inv := data.Invoice
	pdf := newDocument(data.Company)
	if data.Pages > 0 {
		pdf = newArchiveDocument(data.Company, data.Pages)
	}
	pdf.address(data.Company, inv.CustomerName, inv.CustomerAddress)
	title, number := invoiceTitle(inv.InvoiceType), inv.InvoiceNumber
	if inv.Status == domain.StatusDraft {
		title, number = "ENTWURF - "+title, "wird beim Abschluss vergeben"
	}
	pdf.title(title)
	performance := inv.PerformanceDate
	if performance == "" {
		performance = inv.InvoiceDate
	}
	pdf.meta(
		[2]string{"Rechnungsnummer:", number},
		[2]string{"Rechnungsdatum:", formatDate(inv.InvoiceDate)},
		[2]string{"Leistungsdatum:", formatDate(performance)},
		[2]string{"Fällig bis:", formatDate(inv.DueDate)},
		[2]string{"USt-IdNr. des Kunden:", inv.CustomerVatID},
		[2]string{"Leitweg-ID:", inv.LeitwegID},
		[2]string{"Ihre Referenz:", inv.CustomerReference},
		[2]string{"Ihre Bestellnummer:", inv.PurchaseOrderNumber},
		[2]string{"Storno zu Rechnung:", data.reversedNumber()},
		[2]string{"Gutschrift zu Rechnung:", data.creditedInvoice(wording{})},
		[2]string{"Stornogrund:", inv.CancellationReason},
	)
	lines := make([]pdfLine, len(data.Items))
	taxFree, subtotal := inv.TaxFree(), int64(0)
	for i, item := range data.Items {
		line := domain.Line{Quantity: item.Quantity, UnitPrice: item.UnitPrice, DiscountPct: item.DiscountPct}
		rate := item.VatRate
		if taxFree {
			rate = 0
		}
		lines[i] = pdfLine{wording{}.withDuration(item.Description, item.Usage), item.Unit, item.Quantity, item.UnitPrice, item.DiscountPct, rate, line.LineNet()}
		subtotal += line.LineNet()
	}
	groups := domain.InvoiceVatGroups(inv, data.Items)
	pdf.table(lines)
	pdf.totals(invoiceTotalRows(wording{}, inv, data.Items, subtotal, groups))
	pdf.paragraph(taxNote(inv, groups))
	if inv.InvoiceType == domain.InvoiceTypeProforma {
		pdf.paragraph("Dies ist keine Rechnung im Sinne des Umsatzsteuergesetzes und keine Zahlungsaufforderung.")
	}
	pdf.paragraph(joinNonEmpty("\n", paymentTerms(wording{}, inv), discountTerms(wording{}, inv)))
	pdf.paragraph(inv.Notes)
	if inv.EInvoiceFormat == einvoice.FormatXRechnung {
		pdf.paragraph("Lesefassung der elektronischen Rechnung (XRechnung). Maßgeblich ist die XML-Datei.")
	}
	return pdf.PageCount(), pdf.Output(w)
}

// taxNote ist der beim Abschluss festgeschriebene Hinweis. Ältere Rechnungen haben
// keinen; dort bleibt der bisherige Text.
func taxNote(inv *domain.Invoice, groups []domain.VatGroup) string {
	switch {
	case inv.TaxNote != "":
		return inv.TaxNote
	case inv.Status == domain.StatusDraft:
		return inv.TaxNoteFor(groups)
	case inv.Kleinunternehmer:
		return domain.NoteSmallBusiness
	case inv.IsReverseCharge:
		return domain.NoteReverseCharge
	default:
		return ""
	}
}

// GenerateQuotePDF schreibt das Angebot als PDF.
func GenerateQuotePDF(w io.Writer, data QuotePDFData) error {
	q := data.Quote
	pdf := newDocument(data.Company)
	pdf.address(data.Company, q.CustomerName, q.CustomerAddress)
	title := "Angebot"
	if q.Status == domain.QuoteStatusDraft {
		title = "ENTWURF - Angebot"
	}
	pdf.title(title)
	pdf.meta(
		[2]string{"Angebotsnummer:", q.QuoteNumber},
		[2]string{"Datum:", formatDate(q.QuoteDate)},
		[2]string{"Gültig bis:", formatDate(q.ValidUntil)},
		[2]string{"Betreff:", q.Subject},
	)
	pdf.paragraph(q.IntroText)
	lines, subtotal := make([]pdfLine, len(data.Items)), int64(0)
	for i, item := range data.Items {
		line := domain.Line{Quantity: item.Quantity, UnitPrice: item.UnitPrice, DiscountPct: item.DiscountPct}
		lines[i] = pdfLine{wording{}.withDuration(item.Description, item.Usage), item.Unit, item.Quantity, item.UnitPrice, item.DiscountPct, item.VatRate, line.LineNet()}
		subtotal += line.LineNet()
	}
	pdf.table(lines)
	pdf.totals(priceTotals(wording{}, subtotal, q.DiscountPct, q.TotalNet, q.TotalGross, domain.QuoteTotals(q, data.Items).Groups, q.Kleinunternehmer))
	if q.Kleinunternehmer {
		pdf.paragraph(domain.NoteSmallBusiness)
	}
	pdf.paragraph(joinNonEmpty("\n", fmt.Sprintf("Zahlungsziel: %d Tage nach Rechnungsdatum.", q.PaymentTermsDays), quoteDiscountTerms(wording{}, q)))
	pdf.paragraph(q.OutroText)
	if terms := strings.TrimSpace(data.Company.Terms); terms != "" {
		pdf.AddPage()
		pdf.title("Allgemeine Geschäftsbedingungen")
		pdf.paragraph(terms)
	}
	return pdf.Output(w)
}

func dunningText(level string) string {
	switch level {
	case domain.DunningLevelReminder:
		return "sicher haben Sie es nur übersehen: Zur unten genannten Rechnung konnten wir bislang keinen vollständigen Zahlungseingang feststellen. Falls sich Ihre Zahlung mit diesem Schreiben überschneidet, betrachten Sie es bitte als gegenstandslos."
	case domain.DunningLevelDunning1:
		return "trotz unserer Zahlungserinnerung ist die unten genannte Rechnung weiterhin offen. Wir bitten Sie, den Betrag umgehend zu begleichen."
	case domain.DunningLevelDunning2:
		return "auf unsere bisherigen Schreiben haben Sie nicht reagiert. Wir fordern Sie auf, den offenen Betrag innerhalb der genannten Frist zu zahlen."
	default:
		return "trotz mehrfacher Mahnung ist die unten genannte Rechnung weiterhin offen. Sollten Sie die genannte Frist nicht einhalten, behalten wir uns weitere rechtliche Schritte vor."
	}
}

// dunningDeadline gewährt 7 Tage ab Datum des Schreibens.
func dunningDeadline(date string) string { return addDays(date, 7) }

// GenerateDunningPDF schreibt das Mahnschreiben als PDF.
func GenerateDunningPDF(w io.Writer, data DunningPDFData) error {
	inv, entry := data.Invoice, data.Entry
	date := data.Date
	if entry.SentAt != nil {
		date = entry.SentAt.In(berlin).Format(isoDate)
	}
	pdf := newDocument(data.Company)
	pdf.address(data.Company, inv.CustomerName, inv.CustomerAddress)
	pdf.title(fmt.Sprintf("%s zu Rechnung %s", dunningTitle(entry.Level), inv.InvoiceNumber))
	pdf.meta([2]string{"Datum:", formatDate(date)})
	pdf.paragraph("Sehr geehrte Damen und Herren,")
	pdf.paragraph(dunningText(entry.Level))
	paid := ""
	if inv.AmountPaid > 0 {
		paid = centsToEur(inv.AmountPaid)
	}
	credited := ""
	if inv.AmountCredited > 0 {
		credited = centsToEur(inv.AmountCredited)
	}
	fee := ""
	if entry.FeeCents > 0 {
		fee = centsToEur(entry.FeeCents)
	}
	pdf.meta(
		[2]string{"Rechnungsnummer:", inv.InvoiceNumber},
		[2]string{"Rechnungsdatum:", formatDate(inv.InvoiceDate)},
		[2]string{"Fällig seit:", formatDate(inv.DueDate)},
		[2]string{"Rechnungsbetrag:", centsToEur(inv.TotalGross)},
		[2]string{"Bereits gezahlt:", paid},
		[2]string{"Gutgeschrieben:", credited},
		[2]string{"Offener Betrag:", centsToEur(inv.Remaining())},
		[2]string{"Mahngebühr:", fee},
		[2]string{"Zu zahlen:", centsToEur(inv.Remaining() + entry.FeeCents)},
		[2]string{"Zahlbar bis:", formatDate(dunningDeadline(date))},
	)
	pdf.paragraph("Bitte geben Sie bei der Überweisung die Rechnungsnummer an.")
	pdf.paragraph("Mit freundlichen Grüßen\n" + data.Company.Name)
	return pdf.Output(w)
}

func statusLabel(status string) string {
	labels := map[string]string{
		"draft": "Entwurf", "finalized": "Finalisiert", "sent": "Versendet", "paid": "Bezahlt",
		"partial_paid": "Teilweise bezahlt", "overdue": "Überfällig", "cancelled": "Storniert",
	}
	if label, ok := labels[status]; ok {
		return label
	}
	return status
}
