package application

import (
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// sheet ist der Inhalt eines Belegs, unabhängig vom Aussehen.
type sheet struct {
	words                  wording
	title, number, subject string
	draft, priced          bool
	recipient              []string
	facts                  [][2]string
	intro, notes           []string // Texte des einzelnen Belegs
	lines                  []sheetLine
	totals, demand         []piece
	taxNote, terms         string
	fixedTerms             bool   // Zahlungshinweis gehört zum Beleg und ist nicht abschaltbar
	discount               string // vereinbartes Skonto ist Pflichtangabe (§ 14 Abs. 4 Nr. 7 UStG) und steht immer da, ebenso eine verlangte Kaution
	giro                   string
	signTitle              string
	signature              []string
	appendix               string
	created                time.Time
	extra                  map[string]string // belegeigene Platzhalter
}

type sheetLine struct {
	description, discount string
	usage                 domain.Usage
	section, heading      string // Abschnitt und gedruckte Überschrift
	duration, unit        string
	single                bool // Menge 1
	gross, net, rate      int64
	cells                 map[string]string
}

func pricedLine(w wording, description, unit string, usage domain.Usage, line domain.Line, rate int64) sheetLine {
	result := sheetLine{description: description, usage: usage, section: domain.PrintedSection(usage.Section), duration: w.duration(usage), unit: unit,
		single: line.Quantity == domain.Whole(1), gross: domain.Line{Quantity: line.Quantity, UnitPrice: line.UnitPrice}.LineNet(), net: line.LineNet(), rate: rate, cells: map[string]string{
			colQuantity: w.quantity(line.Quantity), colUnit: w.known(unit), colUnitPrice: w.money(line.UnitPrice), colVat: w.percent(rate), colTotal: w.money(line.LineNet())}}
	if line.DiscountPct > 0 {
		result.discount = w.percent(line.DiscountPct)
	}
	if line.UnitPrice == 0 { // im Preis einer anderen Position enthalten
		result.cells[colUnitPrice], result.cells[colTotal] = "", ""
	}
	return result
}

// priceTotals listet Rabatt, Netto, Steuer je Satz und Gesamtbetrag.
func priceTotals(w wording, subtotal, discount, net, gross int64, groups []domain.VatGroup, taxFree bool) []piece {
	var rows []piece
	if discount > 0 {
		rows = append(rows, piece{label: w.say("Zwischensumme"), value: w.money(subtotal)}, piece{label: w.sayf("Gesamtrabatt %s", w.percent(discount)), value: w.money(net - subtotal)})
	}
	rows = append(rows, piece{label: w.say("Nettobetrag"), value: w.money(net)})
	if !taxFree {
		for _, group := range groups {
			rows = append(rows, piece{label: w.sayf("USt. %s auf %s", w.percent(group.Rate), w.money(group.Net)), value: w.money(group.Vat)})
		}
	}
	return append(rows, piece{label: w.say("Gesamtbetrag"), value: w.money(gross), bold: true})
}

// invoiceTotalRows listet bei Belegen mit Abschlägen erst die volle Leistung, dann jeden
// abgezogenen Beleg mit Netto und Steuer und zuletzt den Rest (§ 14 Abs. 5 Satz 2 UStG).
func invoiceTotalRows(w wording, inv *domain.Invoice, items []*domain.InvoiceItem, subtotal int64, rest []domain.VatGroup) []piece {
	listed := inv.Listed()
	if len(listed) == 0 {
		return priceTotals(w, subtotal, inv.DiscountPct, inv.TotalNet, inv.TotalGross, rest, inv.TaxFree())
	}
	service := domain.ServiceTotals(inv, items)
	rows := priceTotals(w, subtotal, inv.DiscountPct, service.Net, service.Gross, service.Groups, inv.TaxFree())
	rows[len(rows)-1].label = w.say("Gesamtbetrag der Leistung")
	rows = append(rows, piece{label: w.say("Bereits berechnet und abgezogen:")})
	for _, deduction := range listed {
		rows = append(rows, piece{label: w.sayf("%s %s vom %s", w.say(invoiceTitle(deduction.InvoiceType)), deduction.Number, w.date(deduction.Date)), value: w.money(-deduction.Gross())})
		for _, group := range deduction.Groups {
			if !inv.TaxFree() {
				rows = append(rows, piece{label: w.sayf("darin netto %s und USt. %s %s", w.money(-group.Net), w.percent(group.Rate), w.money(-group.Vat))})
			}
		}
	}
	remaining := priceTotals(w, 0, 0, inv.TotalNet, inv.TotalGross, rest, inv.TaxFree())
	remaining[0].label, remaining[len(remaining)-1].label = w.say("Restbetrag netto"), w.say("Restbetrag")
	return append(rows, remaining...)
}

func addressLines(name, address string) []string {
	lines := []string{name}
	for _, line := range strings.Split(address, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func invoiceSheet(data InvoicePDFData) *sheet {
	inv, w := data.Invoice, inLanguage(data.Invoice.Language)
	s := &sheet{words: w, title: w.say(invoiceTitle(inv.InvoiceType)), number: inv.InvoiceNumber, priced: true, recipient: addressLines(inv.CustomerName, inv.CustomerAddress), created: inv.CreatedAt}
	number := inv.InvoiceNumber
	if inv.Status == domain.StatusDraft {
		s.draft, s.title, s.number, number = true, w.sayf("ENTWURF - %s", s.title), "", w.say("wird beim Abschluss vergeben")
	}
	if inv.FinalizedAt != nil {
		s.created = *inv.FinalizedAt
	}
	performance, due := firstNonEmpty(inv.PerformanceDate, inv.InvoiceDate), w.date(inv.DueDate)
	if inv.InvoiceType == domain.InvoiceTypeCreditNote {
		due = "" // Eine Gutschrift fordert nichts.
	}
	s.facts = [][2]string{
		{"Rechnungsnummer", number}, {"Rechnungsdatum", w.date(inv.InvoiceDate)}, {"Leistungsdatum", w.date(performance)}, {"Fällig bis", due},
		{"USt-IdNr. des Kunden", inv.CustomerVatID}, {"Leitweg-ID", inv.LeitwegID}, {"Ihre Referenz", inv.CustomerReference}, {"Ihre Bestellnummer", inv.PurchaseOrderNumber},
		{"Storno zu Rechnung", data.reversedNumber()}, {"Gutschrift zu Rechnung", data.creditedInvoice(w)}, {"Stornogrund", inv.CancellationReason},
	}
	taxFree, subtotal := inv.TaxFree(), int64(0)
	for _, item := range data.Items {
		line := domain.Line{Quantity: item.Quantity, UnitPrice: item.UnitPrice, DiscountPct: item.DiscountPct}
		rate := item.VatRate
		if taxFree {
			rate = 0
		}
		subtotal += line.LineNet()
		s.lines = append(s.lines, pricedLine(w, item.Description, item.Unit, item.Usage, line, rate))
	}
	groups := domain.InvoiceVatGroups(inv, data.Items)
	s.totals = invoiceTotalRows(w, inv, data.Items, subtotal, groups)
	s.taxNote, s.terms = w.known(taxNote(inv, groups)), paymentTerms(w, inv)
	s.discount = discountTerms(w, inv)
	if inv.InvoiceType == domain.InvoiceTypeProforma {
		s.notes = append(s.notes, w.say("Dies ist keine Rechnung im Sinne des Umsatzsteuergesetzes und keine Zahlungsaufforderung."))
	}
	if inv.InvoiceType == domain.InvoiceTypeCreditNote {
		s.notes, s.terms = append(s.notes, s.terms), ""
	}
	s.notes = append(s.notes, w.known(inv.Notes))
	if inv.EInvoiceFormat == einvoice.FormatXRechnung {
		s.notes = append(s.notes, w.say("Lesefassung der elektronischen Rechnung (XRechnung). Maßgeblich ist die XML-Datei."))
	}
	transfer := inv.PaymentMeansCode == "" || inv.PaymentMeansCode == einvoice.PaySepaTransfer
	if !s.draft && transfer && domain.LayoutForInvoice(inv.InvoiceType) != domain.LayoutCreditNote && inv.InvoiceType != domain.InvoiceTypeProforma {
		s.giro = giroPayload(data.Company, inv.TotalGross, inv.InvoiceNumber)
	}
	s.extra = map[string]string{"rechnungsnummer": number, "belegnummer": number, "datum": w.date(inv.InvoiceDate), "leistungsdatum": w.date(performance),
		"faellig": due, "betrag": w.money(inv.TotalGross), "kunde": inv.CustomerName}
	return s
}

func quoteSheet(data QuotePDFData) *sheet {
	q, w := data.Quote, inLanguage(data.Quote.Language)
	s := &sheet{words: w, title: w.say("Angebot"), number: q.QuoteNumber, subject: q.Subject, priced: true, recipient: addressLines(q.CustomerName, q.CustomerAddress),
		intro: []string{w.known(q.IntroText)}, notes: []string{w.known(q.OutroText)}, appendix: strings.TrimSpace(data.Company.Terms), created: q.CreatedAt}
	if q.Status == domain.QuoteStatusDraft {
		s.draft, s.title = true, w.sayf("ENTWURF - %s", s.title)
	}
	s.facts = [][2]string{{"Angebotsnummer", q.QuoteNumber}, {"Datum", w.date(q.QuoteDate)}, {"Gültig bis", w.date(q.ValidUntil)}}
	s.quoteItems(q, data.Items)
	s.terms, s.discount = quoteTerms(w, q), joinNonEmpty("\n", quoteDiscountTerms(w, q), depositTerms(w, q))
	s.signTitle, s.signature = w.say("Auftrag erteilt:"), []string{w.say("Ort, Datum"), w.say("Unterschrift des Kunden"), w.say("Name in Druckbuchstaben")}
	s.extra = map[string]string{"angebotsnummer": q.QuoteNumber, "belegnummer": q.QuoteNumber, "datum": w.date(q.QuoteDate), "gueltig_bis": w.date(q.ValidUntil),
		"betrag": w.money(q.TotalGross), "kunde": q.CustomerName}
	return s
}

func quoteTerms(w wording, q *domain.Quote) string {
	if q.PaymentTermsDays == 0 {
		return w.say("Die Zahlung ist sofort nach Erhalt der Rechnung fällig.")
	}
	return w.sayf("Zahlungsziel: %d Tage nach Rechnungsdatum.", q.PaymentTermsDays)
}

func quoteDiscountTerms(w wording, q *domain.Quote) string {
	if !q.Offered() {
		return ""
	}
	return w.sayf("Bei Zahlung innerhalb von %d Tagen nach Rechnungsdatum gewähren wir %s Skonto.", q.CashDiscountDays, w.percent(q.CashDiscountPct))
}

// quoteItems übernimmt Positionen und Summen eines Angebots.
func (s *sheet) quoteItems(q *domain.Quote, items []*domain.QuoteItem) {
	w, subtotal := s.words, int64(0)
	for _, item := range items {
		line := domain.Line{Quantity: item.Quantity, UnitPrice: item.UnitPrice, DiscountPct: item.DiscountPct}
		subtotal += line.LineNet()
		s.lines = append(s.lines, pricedLine(w, item.Description, item.Unit, item.Usage, line, item.VatRate))
	}
	s.totals = priceTotals(w, subtotal, q.DiscountPct, q.TotalNet, q.TotalGross, domain.QuoteTotals(q, items).Groups, q.Kleinunternehmer)
	if q.Kleinunternehmer {
		s.taxNote = w.say(domain.NoteSmallBusiness)
	}
}

func dunningSheet(data DunningPDFData) *sheet {
	inv, entry, date, w := data.Invoice, data.Entry, data.Date, inLanguage(data.Invoice.Language)
	s := &sheet{words: w, title: w.sayf("%s zu Rechnung", w.say(dunningTitle(entry.Level))), number: inv.InvoiceNumber, recipient: addressLines(inv.CustomerName, inv.CustomerAddress)}
	if entry.SentAt != nil {
		date, s.created = entry.SentAt.In(berlin).Format(isoDate), *entry.SentAt
	}
	due := inv.Remaining() + entry.FeeCents
	s.facts = [][2]string{{"Datum", w.date(date)}, {"Rechnungsnummer", inv.InvoiceNumber}, {"Rechnungsdatum", w.date(inv.InvoiceDate)}}
	s.intro = []string{w.say("Sehr geehrte Damen und Herren,"), w.say(dunningText(entry.Level))}
	add := func(label, value string, bold bool) { s.demand = append(s.demand, piece{w.say(label), value, bold}) }
	add("Fällig seit", w.date(inv.DueDate), false)
	add("Rechnungsbetrag", w.money(inv.TotalGross), false)
	if inv.AmountPaid > 0 {
		add("Bereits gezahlt", w.money(inv.AmountPaid), false)
	}
	if inv.AmountCredited > 0 {
		add("Gutgeschrieben", w.money(inv.AmountCredited), false)
	}
	if inv.AmountDiscounted > 0 {
		add("Skonto", w.money(inv.AmountDiscounted), false)
	}
	add("Offener Betrag", w.money(inv.Remaining()), false)
	if entry.FeeCents > 0 {
		add("Mahngebühr", w.money(entry.FeeCents), false)
	}
	add(w.sayf("Zu zahlen bis %s", w.date(dunningDeadline(date))), w.money(due), true)
	s.terms, s.fixedTerms = w.say("Bitte geben Sie bei der Überweisung die Rechnungsnummer an."), true
	s.notes = []string{w.say("Mit freundlichen Grüßen") + "\n" + data.Company.Name}
	s.giro = giroPayload(data.Company, due, inv.InvoiceNumber)
	s.extra = map[string]string{"rechnungsnummer": inv.InvoiceNumber, "belegnummer": inv.InvoiceNumber, "datum": w.date(date), "leistungsdatum": w.date(inv.PerformanceDate),
		"faellig": w.date(dunningDeadline(date)), "betrag": w.money(due), "kunde": inv.CustomerName}
	return s
}

// placeholders stellt alle erlaubten Werte zusammen, jeweils einzeilig.
func (s *sheet) placeholders(company domain.Issuer, snapshot *domain.LayoutSnapshot) map[string]string {
	known, w := snapshot.Context, s.words
	values := map[string]string{
		"firma": company.Name, "strasse": company.Street, "plz": company.Zip, "ort": company.City, "telefon": company.Phone, "email": company.Email,
		"steuernummer": company.TaxNumber, "ustid": company.VatID, "handelsregister": company.TradeRegister, "geschaeftsfuehrung": company.ManagingDirector,
		"kontoinhaber": firstNonEmpty(company.AccountHolder, company.Name), "iban": groupIBAN(company.IBAN), "bic": company.BIC, "bank": company.BankName,
		"kundennummer": known.CustomerNumber, "projekt": known.ProjectName, "projektnummer": known.ProjectNumber,
		"mietbeginn": w.moment(known.RentalStart), "mietende": w.moment(known.RentalEnd), "ansprechpartner": contactPerson(snapshot).Name,
	}
	for key, value := range s.extra {
		values[key] = value
	}
	for key, value := range values {
		values[key] = strings.Join(strings.Fields(value), " ")
	}
	return values
}
