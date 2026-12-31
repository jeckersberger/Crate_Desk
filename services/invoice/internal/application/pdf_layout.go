package application

import (
	"fmt"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf/v2"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const (
	pageLeft  = 20.0
	pageWidth = 170.0
)

// centsToEur zeigt einen Betrag mit Tausenderpunkten, etwa "12.345,67 EUR".
func centsToEur(cents int64) string { return amountText(cents) + " EUR" }

// amountText ist centsToEur ohne Währung.
func amountText(cents int64) string {
	amount := formatDatevAmount(cents)
	first := 0
	if cents < 0 {
		first = 1
	}
	for i := strings.IndexByte(amount, ',') - 3; i > first; i -= 3 {
		amount = amount[:i] + "." + amount[i:]
	}
	return amount
}

// formatPercent zeigt Basispunkte als Prozent ohne überflüssige Nullen.
func formatPercent(basisPoints int64) string {
	value := formatDatevAmount(basisPoints)
	return strings.TrimRight(strings.TrimRight(value, "0"), ",") + " %"
}

func formatDate(value string) string {
	for _, layout := range []string{isoDate, time.RFC3339} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Format("02.01.2006")
		}
	}
	return value
}

// encode wandelt UTF-8 in Windows-1252 für die eingebauten PDF-Schriften um.
// Umlaute, ß und € bleiben erhalten, andere Zeichen werden zu "?".
func encode(value string) string {
	encoder := encoding.ReplaceUnsupported(charmap.Windows1252.NewEncoder())
	result, err := encoder.String(value)
	if err != nil {
		return value
	}
	return strings.ReplaceAll(result, "\x1a", "?")
}

// document ist ein PDF im Hausformat; Schrift und Zeichenumwandlung gehören zusammen.
type document struct {
	*gofpdf.Fpdf
	family string
	encode func(string) string
}

func joinNonEmpty(separator string, values ...string) string {
	kept := values[:0:0]
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			kept = append(kept, strings.TrimSpace(value))
		}
	}
	return strings.Join(kept, separator)
}

func prefixed(label, value string) string {
	if value == "" {
		return ""
	}
	return label + value
}

// newDocument legt Briefkopf und Fußzeile mit Firmen- und Bankdaten an.
func newDocument(company domain.Issuer) document {
	pdf := document{Fpdf: gofpdf.New("P", "mm", "A4", ""), family: "Helvetica", encode: encode}
	pdf.SetCatalogSort(true) // gleiche Rechnung, gleiche Datei
	pdf.AliasNbPages("")
	return pdf.start(company, "{nb}")
}

func (pdf document) start(company domain.Issuer, pages string) document {
	pdf.SetMargins(pageLeft, 15, 20)
	pdf.SetAutoPageBreak(true, 32)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-27)
		pdf.SetDrawColor(200, 200, 200)
		pdf.Line(pageLeft, pdf.GetY(), pageLeft+pageWidth, pdf.GetY())
		pdf.Ln(2)
		pdf.SetFont(pdf.family, "", 7.5)
		pdf.SetTextColor(100, 100, 100)
		holder := company.AccountHolder
		if holder == "" {
			holder = company.Name
		}
		bank := ""
		if company.IBAN != "" {
			bank = joinNonEmpty(" | ", "Kontoinhaber: "+holder, company.BankName, "IBAN: "+company.IBAN, prefixed("BIC: ", company.BIC))
		}
		for _, line := range []string{
			joinNonEmpty(" | ", company.Name, company.Street, joinNonEmpty(" ", company.Zip, company.City), prefixed("Tel. ", company.Phone), company.Email),
			bank,
			joinNonEmpty(" | ", prefixed("Steuernummer: ", company.TaxNumber), prefixed("USt-IdNr.: ", company.VatID), company.TradeRegister, prefixed("Geschäftsführung: ", company.ManagingDirector)),
			fmt.Sprintf("Seite %d von %s", pdf.PageNo(), pages),
		} {
			if line != "" {
				pdf.CellFormat(0, 3.8, pdf.encode(line), "", 1, "C", false, 0, "")
			}
		}
	})
	pdf.AddPage()
	pdf.SetFont(pdf.family, "B", 17)
	pdf.SetTextColor(0, 90, 170)
	pdf.CellFormat(0, 10, pdf.encode(company.Name), "", 1, "R", false, 0, "")
	pdf.Ln(18)
	return pdf
}

// address druckt Absenderzeile und Empfänger.
func (pdf document) address(company domain.Issuer, name, address string) {
	pdf.SetFont(pdf.family, "", 7)
	pdf.SetTextColor(100, 100, 100)
	pdf.CellFormat(0, 4, pdf.encode(joinNonEmpty(" - ", company.Name, company.Street, joinNonEmpty(" ", company.Zip, company.City))), "", 1, "L", false, 0, "")
	pdf.SetFont(pdf.family, "", 10.5)
	pdf.SetTextColor(0, 0, 0)
	pdf.MultiCell(90, 5, pdf.encode(name), "", "L", false)
	for _, line := range strings.Split(address, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			pdf.MultiCell(90, 5, pdf.encode(line), "", "L", false)
		}
	}
	pdf.Ln(12)
}

func (pdf document) title(text string) {
	pdf.SetFont(pdf.family, "B", 15)
	pdf.SetTextColor(0, 0, 0)
	pdf.MultiCell(0, 8, pdf.encode(text), "", "L", false)
	pdf.Ln(2)
}

// meta druckt Bezeichnung und Wert je Zeile; leere Werte entfallen.
func (pdf document) meta(pairs ...[2]string) {
	pdf.SetFont(pdf.family, "", 10)
	for _, pair := range pairs {
		if pair[1] != "" {
			pdf.CellFormat(45, 5.5, pdf.encode(pair[0]), "", 0, "L", false, 0, "")
			pdf.MultiCell(0, 5.5, pdf.encode(pair[1]), "", "L", false)
		}
	}
	pdf.Ln(5)
}

func (pdf document) paragraph(text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	pdf.SetFont(pdf.family, "", 10)
	pdf.SetTextColor(0, 0, 0)
	pdf.MultiCell(0, 5, pdf.encode(text), "", "L", false)
	pdf.Ln(4)
}

type pdfLine struct {
	description, unit             string
	quantity                      domain.Quantity
	unitPrice, discount, vat, net int64
}

var columnWidths = []float64{9, 68, 14, 18, 25, 12, 24}

func (pdf document) tableHeader() {
	pdf.SetFillColor(0, 90, 170)
	pdf.SetDrawColor(210, 210, 210)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont(pdf.family, "B", 8.5)
	for i, header := range []string{"Pos.", "Beschreibung", "Menge", "Einheit", "Einzelpreis", "USt.", "Netto"} {
		align := "L"
		if i == 2 || i > 3 {
			align = "R"
		}
		pdf.CellFormat(columnWidths[i], 7, pdf.encode(header), "", 0, align, true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFont(pdf.family, "", 9)
}

// rows bricht Text auf die Spaltenbreite um.
func (pdf document) rows(text string, width float64) []string {
	if pdf.family == archiveFamily {
		return pdf.SplitText(pdf.encode(text), width)
	}
	var rows []string
	for _, row := range pdf.SplitLines([]byte(pdf.encode(text)), width) {
		rows = append(rows, string(row))
	}
	return rows
}

// table druckt die Positionen; lange Beschreibungen brechen um, die Kopfzeile
// wiederholt sich auf jeder Seite.
func (pdf document) table(lines []pdfLine) {
	pdf.tableHeader()
	_, pageHeight := pdf.GetPageSize()
	for i, line := range lines {
		text := line.description
		if line.discount > 0 {
			text += "\nabzgl. " + formatPercent(line.discount) + " Rabatt"
		}
		rows := pdf.rows(text, columnWidths[1])
		for start := 0; start < len(rows); start++ {
			if pdf.GetY()+5 > pageHeight-34 {
				pdf.AddPage()
				pdf.tableHeader()
			}
			cells := make([]string, 7)
			if start == 0 {
				cells = []string{fmt.Sprint(i + 1), "", line.quantity.German(), pdf.encode(line.unit), centsToEur(line.unitPrice), formatPercent(line.vat), centsToEur(line.net)}
			}
			cells[1] = rows[start]
			for column, cell := range cells {
				align := "L"
				if column == 2 || column > 3 {
					align = "R"
				}
				pdf.CellFormat(columnWidths[column], 5, cell, "", 0, align, false, 0, "")
			}
			pdf.Ln(-1)
		}
		pdf.Line(pageLeft, pdf.GetY()+0.5, pageLeft+pageWidth, pdf.GetY()+0.5)
		pdf.Ln(1.5)
	}
	pdf.Ln(3)
}

// totals druckt Rabatt, Netto, Steuer je Satz, Abzüge und Gesamtbetrag.
func (pdf document) totals(rows []piece) {
	_, pageHeight := pdf.GetPageSize()
	if pdf.GetY()+18+float64(len(rows))*6 > pageHeight-34 {
		pdf.AddPage()
	}
	for _, entry := range rows {
		style := ""
		if entry.bold {
			style = "B"
		}
		pdf.SetFont(pdf.family, style, 10)
		pdf.SetX(pageLeft + 20)
		pdf.CellFormat(120, 6, pdf.encode(entry.label), "", 0, "R", false, 0, "")
		pdf.CellFormat(30, 6, entry.value, "", 1, "R", false, 0, "")
	}
	pdf.Ln(6)
}
