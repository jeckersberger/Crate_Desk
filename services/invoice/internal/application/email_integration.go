package application

import (
	"bytes"
	"html/template"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type emailRow struct{ Label, Value string }

type emailContent struct {
	Lang, Greeting, Fallback, Regards                   string
	CompanyName, CustomerName, Intro, Total, TotalLabel string
	Link, LinkLabel, Closing                            string
	Rows                                                []emailRow
}

// emailTemplate ist das gemeinsame Aussehen aller Finanz-E-Mails. html/template
// maskiert alle eingesetzten Werte.
var emailTemplate = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head><meta charset="utf-8"></head>
<body style="font-family: 'Segoe UI', Arial, sans-serif; max-width: 600px; margin: 0 auto; padding: 20px; color: #333;">
  <div style="border-bottom: 3px solid #005ab6; padding-bottom: 16px; margin-bottom: 24px;">
    <h2 style="margin: 0; color: #005ab6;">{{.CompanyName}}</h2>
  </div>
  <p>{{.Greeting}}</p>
  <p>{{.Intro}}</p>
  <table style="width: 100%; border-collapse: collapse; background: #f8f9fa; margin: 20px 0;">
    {{range .Rows}}<tr><td style="padding: 6px 16px; color: #666;">{{.Label}}</td><td style="padding: 6px 16px; text-align: right;">{{.Value}}</td></tr>
    {{end}}<tr style="border-top: 1px solid #ddd;"><td style="padding: 10px 16px; font-weight: bold;">{{.TotalLabel}}</td><td style="padding: 10px 16px; font-weight: bold; text-align: right; color: #005ab6;">{{.Total}}</td></tr>
  </table>
  {{if .Link}}<p><a href="{{.Link}}" style="display: inline-block; background: #005ab6; color: #fff; padding: 12px 20px; border-radius: 6px; text-decoration: none;">{{.LinkLabel}}</a></p>
  <p style="font-size: 12px; color: #666;">{{.Fallback}} {{.Link}}</p>{{end}}
  <p>{{.Closing}}</p>
  <p>{{.Regards}}<br><strong>{{.CompanyName}}</strong></p>
</body>
</html>`))

const emailQuestions = "Bei Fragen stehen wir Ihnen gerne zur Verfügung."

func renderEmail(w wording, content emailContent) (string, error) {
	content.Lang, content.Greeting = firstNonEmpty(w.code, germanCode), w.sayf("Guten Tag %s,", content.CustomerName)
	content.Fallback, content.Regards = w.say("Falls die Schaltfläche nicht funktioniert:"), w.say("Mit freundlichen Grüßen")
	content.Intro, content.TotalLabel, content.LinkLabel = w.say(content.Intro), w.say(content.TotalLabel), w.say(content.LinkLabel)
	for i := range content.Rows {
		content.Rows[i].Label = w.say(content.Rows[i].Label)
	}
	var buffer bytes.Buffer
	if err := emailTemplate.Execute(&buffer, content); err != nil {
		return "", err
	}
	return buffer.String(), nil
}

// RenderInvoiceEmailHTML erzeugt den Text der Rechnungs-E-Mail.
func RenderInvoiceEmailHTML(inv *domain.Invoice, companyName string) (string, error) {
	w := inLanguage(inv.Language)
	title, totalLabel := w.say(invoiceTitle(inv.InvoiceType)), "Gesamtbetrag"
	if inv.InvoiceType == domain.InvoiceTypeFinal {
		totalLabel = "Restbetrag"
	}
	rows := []emailRow{{"Nummer", inv.InvoiceNumber}, {"Datum", w.date(inv.InvoiceDate)}}
	if inv.DueDate != "" && inv.InvoiceType != domain.InvoiceTypeReversal {
		rows = append(rows, emailRow{"Fällig bis", w.date(inv.DueDate)})
	}
	if discount := inv.CashDiscountOffered(); discount > 0 {
		rows = append(rows, emailRow{w.sayf("Mit %s Skonto bis %s", w.percent(inv.CashDiscountPct), w.date(inv.CashDiscountUntil())), w.money(inv.TotalGross - discount)})
	}
	closing := "Das Dokument finden Sie als PDF im Anhang."
	switch inv.EInvoiceFormat {
	case einvoice.FormatZUGFeRD:
		closing = "Das Dokument finden Sie als E-Rechnung (ZUGFeRD, PDF mit eingebetteten Rechnungsdaten) im Anhang."
	case einvoice.FormatXRechnung:
		closing = "Im Anhang finden Sie die E-Rechnung als XML-Datei (XRechnung) und eine Lesefassung als PDF. Maßgeblich ist die XML-Datei."
	}
	return renderEmail(w, emailContent{
		CompanyName: companyName, CustomerName: inv.CustomerName, Rows: rows, TotalLabel: totalLabel, Total: w.money(inv.TotalGross),
		Intro:   w.sayf("anbei erhalten Sie die %s %s vom %s.", title, inv.InvoiceNumber, w.date(inv.InvoiceDate)),
		Closing: w.say(closing) + " " + w.say(emailQuestions),
	})
}

// RenderQuoteEmailHTML erzeugt den Text der Angebots-E-Mail mit Link zur Annahme.
func RenderQuoteEmailHTML(q *domain.Quote, companyName, link string) (string, error) {
	w := inLanguage(q.Language)
	return renderEmail(w, emailContent{
		CompanyName: companyName, CustomerName: q.CustomerName, TotalLabel: "Gesamtbetrag", Total: w.money(q.TotalGross),
		Rows:  []emailRow{{"Angebot", q.QuoteNumber}, {"Datum", w.date(q.QuoteDate)}, {"Gültig bis", w.date(q.ValidUntil)}},
		Intro: "anbei erhalten Sie unser Angebot. Über den folgenden Link können Sie es ansehen und direkt annehmen oder ablehnen.",
		Link:  link, LinkLabel: "Angebot ansehen",
		Closing: w.say("Das Angebot finden Sie auch als PDF im Anhang.") + " " + w.say(emailQuestions),
	})
}

// RenderConfirmationEmailHTML erzeugt den Text zur Auftragsbestätigung.
func RenderConfirmationEmailHTML(d *domain.BusinessDocument, q *domain.Quote, companyName string) (string, error) {
	w := inLanguage(q.Language)
	return renderEmail(w, emailContent{
		CompanyName: companyName, CustomerName: q.CustomerName, TotalLabel: "Gesamtbetrag", Total: w.money(q.TotalGross),
		Rows:    []emailRow{{"Auftragsbestätigung", d.Number}, {"Datum", w.date(d.DocumentDate)}, {"Zu Angebot", q.QuoteNumber}},
		Intro:   "vielen Dank für Ihren Auftrag. Anbei erhalten Sie unsere Auftragsbestätigung.",
		Closing: w.say("Die Auftragsbestätigung finden Sie als PDF im Anhang.") + " " + w.say(emailQuestions),
	})
}

// RenderDunningEmailHTML erzeugt den Text einer Mahnung.
func RenderDunningEmailHTML(inv *domain.Invoice, entry *domain.DunningEntry, companyName string) (string, error) {
	w := inLanguage(inv.Language)
	rows := []emailRow{{"Rechnung", inv.InvoiceNumber}, {"Fällig seit", w.date(inv.DueDate)}, {"Offener Betrag", w.money(inv.Remaining())}}
	if entry.FeeCents > 0 {
		rows = append(rows, emailRow{"Mahngebühr", w.money(entry.FeeCents)})
	}
	rows = append(rows, emailRow{"Zahlbar bis", w.date(dunningDeadline(Today()))})
	return renderEmail(w, emailContent{
		CompanyName: companyName, CustomerName: inv.CustomerName, Intro: dunningText(entry.Level), Rows: rows,
		TotalLabel: "Zu zahlen", Total: w.money(inv.Remaining() + entry.FeeCents),
		Closing: w.say("Mahnschreiben und Rechnung finden Sie als PDF im Anhang."),
	})
}
