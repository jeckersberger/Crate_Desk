package application

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func sampleCompany() domain.Issuer {
	return domain.Issuer{Name: "Beispiel Verleih GmbH", Street: "Lagerweg 7", Zip: "54321", City: "Beispielstadt", Phone: "030 123456", Email: "info@example.com",
		TaxNumber: "12/345/67890", VatID: "DE123456789", TradeRegister: "Amtsgericht Beispielstadt, HRB 12345", ManagingDirector: "Max Beispiel",
		IBAN: "DE02120300000000202051", BIC: "BYLADEM1001", BankName: "Beispielbank", ContactName: "Lena Beispiel"}
}

// transparentLogo ist ein PNG mit durchsichtigem Grund.
func transparentLogo(t *testing.T) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, 400, 120))
	for x := range 400 {
		for y := range 120 {
			if (x-60)*(x-60)+(y-60)*(y-60) < 55*55 || x > 140 && y > 40 && y < 80 {
				picture.SetNRGBA(x, y, color.NRGBA{200, 40, 60, 255})
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func sampleSnapshot(settings domain.LayoutSettings, kind string, logo []byte) *domain.LayoutSnapshot {
	style, content := resolveLayout(settings, kind)
	return &domain.LayoutSnapshot{Renderer: sheetRenderer, Type: kind, Style: style, Content: content, Logo: logo,
		Context: sampleContext(&domain.Contact{Name: "Lena Beispiel", Phone: "030 123456-12", Email: "lena@example.com"})}
}

func render(t *testing.T, kind string, settings domain.LayoutSettings, company domain.Issuer, logo []byte) []byte {
	t.Helper()
	if err := validateSettings(&settings); err != nil {
		t.Fatal(err)
	}
	raw, err := renderSheet(sampleSheet(kind, "de", company), company, sampleSnapshot(settings, kind, logo))
	if err != nil {
		t.Fatal(err)
	}
	saveSample(t, kind, raw)
	return raw
}

// saveSample legt den Beleg zum Ansehen ab, wenn LAYOUT_SAMPLES einen Ordner nennt.
func saveSample(t *testing.T, kind string, raw []byte) {
	t.Helper()
	if folder := os.Getenv("LAYOUT_SAMPLES"); folder != "" {
		name := filepath.Base(t.Name()) + "_" + kind + ".pdf"
		if err := os.WriteFile(filepath.Join(folder, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultLayoutsRender(t *testing.T) {
	for _, kind := range domain.LayoutTypes {
		found := words(t, render(t, kind, defaultSettings(), sampleCompany(), transparentLogo(t)), fontDejaVu)
		if problems := overlaps(found); len(problems) > 0 {
			t.Errorf("%s: %q", kind, problems)
		}
	}
}

// Alles eingeschaltet, andere Plätze, andere Schrift: nichts darf fehlen oder sich überdecken.
func TestFullLayoutsRender(t *testing.T) {
	settings := defaultSettings()
	settings.Style = domain.LayoutStyle{LogoPosition: "left", LogoWidth: 60, AccentColor: "#C8283C", Font: "carlito", FontSize: 11, Window: "A", TableHeader: "lines", RowStripes: true,
		Blocks: map[string]string{domain.BlockCompany: domain.SlotHeaderRight, domain.BlockDocument: domain.SlotInfo, domain.BlockTax: domain.SlotHeaderRight,
			domain.BlockRegister: domain.SlotFooter1, domain.BlockBank: domain.SlotBelowTotals, domain.BlockTaxNote: domain.SlotBelowTitle},
		Footer: []string{"", "{{firma}}\n{{telefon}}", "Es gelten unsere Mietbedingungen.", "www.example.com"}}
	for kind, document := range settings.Documents {
		for key := range document.Content.Options {
			document.Content.Options[key] = true
		}
		for i := range document.Content.Columns {
			document.Content.Columns[i].Visible = true
		}
		document.Content.PaymentTerms = "Zahlbar bis {{faellig}} auf {{iban}}."
		for _, position := range textPositions {
			document.Content.Texts = append(document.Content.Texts, domain.LayoutText{Enabled: true, Title: "Hinweis " + position.Label, Text: "Eigener Text für {{kunde}} zum Projekt {{projekt}}.", Position: position.Key})
		}
		settings.Documents[kind] = document
	}
	for _, kind := range domain.LayoutTypes {
		found := words(t, render(t, kind, settings, sampleCompany(), transparentLogo(t)), "carlito")
		if problems := overlaps(found); len(problems) > 0 {
			t.Errorf("%s: %q", kind, problems)
		}
	}
}

func TestCreditNoteHasNoDueDate(t *testing.T) {
	invoice := sampleInvoice(func(inv *domain.Invoice) { inv.DueDate = "2026-06-01" })
	due := func() (value string) {
		for _, fact := range invoiceSheet(InvoicePDFData{Invoice: invoice, Items: standardItems()}).facts {
			if fact[0] == "Fällig bis" {
				value = fact[1]
			}
		}
		return value
	}
	if due() != "01.06.2026" {
		t.Fatalf("Rechnung: %q", due())
	}
	if invoice.InvoiceType = domain.InvoiceTypeCreditNote; due() != "" {
		t.Fatalf("Gutschrift: %q", due())
	}
}
