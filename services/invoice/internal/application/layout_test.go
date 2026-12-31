package application

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// squeezed entfernt alle Leerräume, damit Umbrüche beim Suchen nicht stören.
func squeezed(text string) string { return strings.Join(strings.Fields(text), "") }

func mandatoryTexts(company domain.Issuer) map[string][]string {
	return map[string][]string{
		domain.BlockCompany:  {company.Name, company.Street, company.Zip + " " + company.City},
		domain.BlockDocument: {sampleNumber("RE", "00042"), formatDate(Today()), formatDate(sampleDay(-1))},
		domain.BlockTax:      {company.TaxNumber, company.VatID},
		domain.BlockRegister: {company.TradeRegister, company.ManagingDirector},
		domain.BlockBank:     {groupIBAN(company.IBAN), company.BIC},
		domain.BlockTaxNote:  {domain.NoteSmallBusiness},
	}
}

func checkMandatory(t *testing.T, name string, raw []byte, font string, company domain.Issuer) {
	t.Helper()
	found := words(t, raw, font)
	text := squeezed(allText(found))
	for block, wanted := range mandatoryTexts(company) {
		for _, want := range wanted {
			if !strings.Contains(text, squeezed(want)) {
				t.Errorf("%s: %s fehlt: %q", name, block, want)
			}
		}
	}
	if problems := overlaps(found); len(problems) > 0 {
		t.Errorf("%s: Überdeckung %q", name, problems)
	}
}

// Jeder Pflichtblock steht an jedem erlaubten Platz vollständig und ohne Überdeckung.
func TestMandatoryBlocksCanBeMovedEverywhere(t *testing.T) {
	company := sampleCompany()
	company.SmallBusiness = true
	for _, rule := range blockRules {
		for _, slot := range rule.Slots {
			for _, window := range []string{"A", "B"} {
				settings := defaultSettings()
				settings.Style.Window = window
				settings.Style.Blocks[rule.Key] = slot
				checkMandatory(t, rule.Key+" in "+slot+" "+window, render(t, domain.LayoutInvoice, settings, company, transparentLogo(t)), fontDejaVu, company)
			}
		}
	}
}

// Teilen sich viele Blöcke einen Platz, stehen sie untereinander.
func TestMandatoryBlocksShareSlots(t *testing.T) {
	company := sampleCompany()
	company.SmallBusiness = true
	company.Name = "Beispiel Veranstaltungstechnik und Gerätevermietung Musterstadt GmbH & Co. KG"
	for _, slot := range []string{domain.SlotHeaderLeft, domain.SlotHeaderCenter, domain.SlotHeaderRight, domain.SlotInfo, domain.SlotFooter1, domain.SlotFooter4, domain.SlotBelowTotals} {
		for _, logo := range []string{"left", "center", "right", "none"} {
			for _, window := range []string{"A", "B"} {
				settings := defaultSettings()
				settings.Style.LogoPosition, settings.Style.Window, settings.Style.LogoWidth = logo, window, 90
				for _, rule := range blockRules {
					if slices.Contains(rule.Slots, slot) {
						settings.Style.Blocks[rule.Key] = slot
					}
				}
				checkMandatory(t, slot+", Logo "+logo+", "+window, render(t, domain.LayoutInvoice, settings, company, transparentLogo(t)), fontDejaVu, company)
			}
		}
	}
}

func TestLongInvoicesKeepEverything(t *testing.T) {
	company, settings := sampleCompany(), defaultSettings()
	inv, items := exampleInvoice(wording{}, domain.InvoiceTypeInvoice, false)
	inv.CustomerAddress = "Abteilung Einkauf und Beschaffung\nz. Hd. Frau Dr. Erika Mustermann-Beispiel\nGebäude 4, 3. Stock\nHintereingang\nBeispielstraße 12\n12345 Musterstadt\nDeutschland"
	inv.Notes = strings.Repeat("Ein längerer Hinweis zur Veranstaltung. ", 80)
	for i := range 90 {
		items = append(items, &domain.InvoiceItem{Description: fmt.Sprintf("Gerät %03d %s", i, strings.Repeat("mit ausführlicher Beschreibung ", i%6)), Quantity: domain.Whole(1), Unit: "Stück", UnitPrice: 123_456_789, VatRate: 1900})
	}
	totals := domain.InvoiceTotals(inv, items)
	inv.TotalNet, inv.TotalVat, inv.TotalGross = totals.Net, totals.Vat, totals.Gross
	raw, err := renderSheet(invoiceSheet(InvoicePDFData{Invoice: inv, Items: items, Company: company}), company, sampleSnapshot(settings, domain.LayoutInvoice, transparentLogo(t)))
	if err != nil {
		t.Fatal(err)
	}
	found := words(t, raw, fontDejaVu)
	text, pages := squeezed(allText(found)), found[len(found)-1].page
	for i := range 90 {
		if !strings.Contains(text, fmt.Sprintf("Gerät%03d", i)) {
			t.Errorf("Position %d fehlt", i)
		}
	}
	for page := 1; page <= pages; page++ {
		if !strings.Contains(text, squeezed(fmt.Sprintf("Seite %d von %d", page, pages))) {
			t.Errorf("Seitenzahl %d von %d fehlt", page, pages)
		}
	}
	if strings.Count(text, "Einzelpreis") < pages-2 || !strings.Contains(text, squeezed(centsToEur(inv.TotalGross))) || !strings.Contains(text, "Deutschland") {
		t.Error("Kopfzeile, Gesamtbetrag oder Anschrift fehlt")
	}
	if problems := overlaps(found); len(problems) > 0 {
		t.Errorf("Überdeckung: %q", problems)
	}
}

func TestSettingsCannotDropMandatoryData(t *testing.T) {
	invoiceContent := func(change func(*domain.LayoutContent)) func(*domain.LayoutSettings) {
		return func(settings *domain.LayoutSettings) {
			document := settings.Documents[domain.LayoutInvoice]
			change(&document.Content)
			settings.Documents[domain.LayoutInvoice] = document
		}
	}
	hide := func(key string) func(*domain.LayoutSettings) {
		return invoiceContent(func(content *domain.LayoutContent) {
			for i := range content.Columns {
				if content.Columns[i].Key == key {
					content.Columns[i].Visible = false
				}
			}
		})
	}
	text := func(entry domain.LayoutText) func(*domain.LayoutSettings) {
		return invoiceContent(func(content *domain.LayoutContent) { content.Texts = append(content.Texts, entry) })
	}
	own := func(change func(*domain.LayoutStyle)) func(*domain.LayoutSettings) {
		return func(settings *domain.LayoutSettings) {
			document, style := settings.Documents[domain.LayoutInvoice], defaultStyle()
			change(&style)
			document.Style = &style
			settings.Documents[domain.LayoutInvoice] = document
		}
	}
	for name, test := range map[string]struct {
		change func(*domain.LayoutSettings)
		want   string
	}{
		"Block entfernt":              {func(s *domain.LayoutSettings) { delete(s.Style.Blocks, domain.BlockTax) }, "nicht entfernt werden"},
		"Block ohne Platz":            {func(s *domain.LayoutSettings) { s.Style.Blocks[domain.BlockCompany] = "" }, "nicht entfernt werden"},
		"Block in eigener Gestaltung": {own(func(s *domain.LayoutStyle) { delete(s.Blocks, domain.BlockTaxNote) }), "nicht entfernt werden"},
		"unerlaubter Platz":           {func(s *domain.LayoutSettings) { s.Style.Blocks[domain.BlockBank] = domain.SlotHeaderLeft }, "an diesem Platz"},
		"erfundener Platz":            {func(s *domain.LayoutSettings) { s.Style.Blocks[domain.BlockBank] = "hidden" }, "an diesem Platz"},
		"erfundener Block":            {func(s *domain.LayoutSettings) { s.Style.Blocks["werbung"] = domain.SlotFooter1 }, "unbekannt"},
		"Menge ausgeblendet":          {hide(colQuantity), "§ 14"},
		"Artikel ausgeblendet":        {hide(colDescription), "§ 14"},
		"Gesamt ausgeblendet":         {hide(colTotal), "§ 14"},
		"Spalten gelöscht":            {invoiceContent(func(c *domain.LayoutContent) { c.Columns = c.Columns[:1] }), "fehlt"},
		"Spalte doppelt":              {invoiceContent(func(c *domain.LayoutContent) { c.Columns = append(c.Columns, c.Columns[0]) }), "doppelt"},
		"unbekannte Angabe":           {invoiceContent(func(c *domain.LayoutContent) { c.Options["ohne_steuer"] = true }), "nicht vorgesehen"},
		"Vorlage fehlt":               {func(s *domain.LayoutSettings) { delete(s.Documents, domain.LayoutDunning) }, "fehlt"},
		"unbekannte Belegart":         {func(s *domain.LayoutSettings) { s.Documents["kassenbon"] = domain.LayoutDocument{} }, "unbekannt"},
		"unbekannter Platzhalter":     {text(domain.LayoutText{Text: "{{passwort}}", Position: "before_items"}), "{{passwort}}"},
		"Vorlagensprache":             {text(domain.LayoutText{Text: "{{.Company.IBAN}}", Position: "before_items"}), "unbekannt"},
		"Funktionsaufruf":             {text(domain.LayoutText{Text: "{{ printf \"x\" }}", Position: "before_items"}), "unbekannt"},
		"Text zu lang":                {text(domain.LayoutText{Text: strings.Repeat("x", maxLayoutText+1), Position: "before_items"}), "Textblock"},
		"Text leer":                   {text(domain.LayoutText{Position: "before_items"}), "leer"},
		"Text ohne Position":          {text(domain.LayoutText{Text: "x", Position: "oben"}), "Position"},
		"Steuerzeichen":               {text(domain.LayoutText{Text: "a\x00b", Position: "before_items"}), "ungültige Zeichen"},
		"zu viele Texte": {invoiceContent(func(c *domain.LayoutContent) {
			c.Texts = slices.Repeat([]domain.LayoutText{{Text: "x", Position: "before_items"}}, maxLayoutTexts+1)
		}), "höchstens"},
		"fester Kontakt ohne Name": {invoiceContent(func(c *domain.LayoutContent) { c.Contact.Mode = "fixed" }), "Namen"},
		"Farbe":                    {func(s *domain.LayoutSettings) { s.Style.AccentColor = "red;}" }, "Farbe"},
		"Schrift":                  {func(s *domain.LayoutSettings) { s.Style.Font = "../../etc/passwd" }, "Schrift"},
		"Schriftgröße":             {func(s *domain.LayoutSettings) { s.Style.FontSize = 2 }, "Schriftgröße"},
		"Fußzeile zu lang":         {func(s *domain.LayoutSettings) { s.Style.Footer = []string{strings.Repeat("a\n", 12)} }, "Zeilen"},
	} {
		settings := defaultSettings()
		test.change(&settings)
		if err := validateSettings(&settings); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	settings := defaultSettings()
	if err := validateSettings(&settings); err != nil {
		t.Errorf("Standardvorlagen: %v", err)
	}
}

// Werte aus dem Beleg werden nie selbst als Platzhalter oder PDF-Befehl gelesen.
func TestPlaceholdersAreReplacedOnce(t *testing.T) {
	company := sampleCompany()
	inv, items := exampleInvoice(wording{}, domain.InvoiceTypeInvoice, false)
	inv.CustomerName = "{{iban}} (Tj) \\ ET Q"
	settings := defaultSettings()
	document := settings.Documents[domain.LayoutInvoice]
	document.Content.Intro = "Für {{kunde}}.\nUSt {{ustid}}\nProjekt {{projekt}}"
	settings.Documents[domain.LayoutInvoice] = document
	snapshot := sampleSnapshot(settings, domain.LayoutInvoice, nil)
	snapshot.Context = domain.LayoutContext{}
	raw, err := renderSheet(invoiceSheet(InvoicePDFData{Invoice: inv, Items: items, Company: company}), company, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	text := allText(words(t, raw, fontDejaVu))
	if !strings.Contains(text, `Für {{iban}} (Tj) \ ET Q.`) || !strings.Contains(text, "USt DE123456789") || strings.Contains(text, "\nProjekt") {
		t.Fatalf("Platzhalter falsch ersetzt:\n%s", text)
	}
}

func TestOptionsAndTextsAppear(t *testing.T) {
	settings := defaultSettings()
	document := settings.Documents[domain.LayoutDeliveryNote]
	document.Content.Options[optContactPerson], document.Content.Options[optSignature], document.Content.Options[optPageNumbers] = false, false, false
	document.Content.Texts = []domain.LayoutText{{Enabled: true, Title: "Rückgabe", Text: "Bis Montag.", Position: "after_totals"}, {Enabled: false, Text: "Ausgeschaltet", Position: "after_totals"},
		{Enabled: true, Text: "Danach.", Position: "after_totals"}}
	settings.Documents[domain.LayoutDeliveryNote] = document
	text := allText(words(t, render(t, domain.LayoutDeliveryNote, settings, sampleCompany(), nil), fontDejaVu))
	for _, absent := range []string{"Lena Beispiel", "Unterschrift", "Seite 1", "Ausgeschaltet"} {
		if strings.Contains(text, absent) {
			t.Errorf("%q sollte fehlen", absent)
		}
	}
	first, second := strings.Index(text, "Bis Montag."), strings.Index(text, "Danach.")
	if first < 0 || second < first {
		t.Error("Textblöcke fehlen oder stehen in falscher Reihenfolge")
	}
	document.Content.Options[optContactPerson] = true
	document.Content.Contact = domain.LayoutContact{Mode: "fixed", Name: "Zentrale", Phone: "0800 1"}
	settings.Documents[domain.LayoutDeliveryNote] = document
	if text = allText(words(t, render(t, domain.LayoutDeliveryNote, settings, sampleCompany(), nil), fontDejaVu)); !strings.Contains(text, "Zentrale") || !strings.Contains(text, "0800 1") || strings.Contains(text, "Lena") {
		t.Error("fester Ansprechpartner fehlt")
	}
}

// ZUGFeRD: Das XML bleibt lesbar, alle Schriften sind eingebettet, das Logo hat keine Transparenz.
func TestDesignedZugferdStaysArchivable(t *testing.T) {
	inv, items, issuer := sampleInvoice(nil), standardItems(), sampleIssuer()
	inv.EInvoiceFormat = einvoice.FormatZUGFeRD
	if err := errors.Join(validateInvoice(inv), applyInvoiceTotals(inv, items)); err != nil {
		t.Fatal(err)
	}
	xml, err := createEInvoice(inv, items, issuer, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	inv.Status, inv.FinalizedAt = domain.StatusFinalized, &now
	data := InvoicePDFData{Invoice: inv, Items: items, Company: *issuer}
	for _, font := range sheetFonts {
		settings := defaultSettings()
		settings.Style.Font = font.key
		document := settings.Documents[domain.LayoutInvoice]
		document.Content.Options[optGiroCode] = true
		document.Content.Intro = "Zeichen ohne Schriftbild: \U0001F600 \u4e2d"
		settings.Documents[domain.LayoutInvoice] = document
		snapshot := sampleSnapshot(settings, domain.LayoutInvoice, transparentLogo(t))
		raw, err := designedInvoice(data, snapshot, xml)
		if err != nil {
			t.Fatal(err)
		}
		again, err := designedInvoice(data, snapshot, xml)
		if err != nil || !bytes.Equal(raw, again) {
			t.Errorf("%s: dieselbe Rechnung ergibt nicht dasselbe PDF", font.key)
		}
		received, err := einvoice.Read(raw)
		if err != nil || received.Document.Number != inv.InvoiceNumber || received.Document.Totals.Gross != inv.TotalGross {
			t.Errorf("%s: XML nicht lesbar: %v", font.key, err)
		}
		for _, forbidden := range []string{"/SMask", "/ca ", "/CA ", "/BaseFont /Helvetica", "/Encrypt", "/JavaScript"} {
			if bytes.Contains(raw, []byte(forbidden)) {
				t.Errorf("%s: %s ist in PDF/A nicht erlaubt", font.key, forbidden)
			}
		}
		if !bytes.Contains(raw, []byte("pdfaid:part>3")) || bytes.Count(raw, []byte("/FontFile2")) != 2 {
			t.Errorf("%s: Schriften oder Kennzeichnung fehlen", font.key)
		}
	}
}

func TestGiroCode(t *testing.T) {
	company := sampleCompany()
	want := "BCD\n002\n1\nSCT\nBYLADEM1001\nBeispiel Verleih GmbH\nDE02120300000000202051\nEUR1190.05\n\n\nRE-2026-00001"
	if got := giroPayload(company, 119_005, "RE-2026-00001"); got != want {
		t.Errorf("Inhalt:\n%s", got)
	}
	if code := giroModules(want); len(code) == 0 {
		t.Error("kein Code")
	}
	company.Name = "Firma\nEUR1.00"
	if payload := giroPayload(company, 100, "x\ny"); strings.Count(payload, "\n") != 10 {
		t.Errorf("Zeilen eingeschleust: %q", payload)
	}
	wrong := company
	wrong.IBAN = "DE03120300000000202051"
	for name, payload := range map[string]string{"kein Betrag": giroPayload(company, 0, ""), "negativ": giroPayload(company, -5, ""), "Prüfziffer falsch": giroPayload(wrong, 100, ""), "ohne IBAN": giroPayload(domain.Issuer{Name: "x"}, 100, "")} {
		if payload != "" {
			t.Errorf("%s: %q", name, payload)
		}
	}
	for change, allowed := range map[string]bool{"": true, einvoice.PaySepaTransfer: true, einvoice.PayCash: false, einvoice.PayOnline: false} {
		inv, items := exampleInvoice(wording{}, domain.InvoiceTypeInvoice, false)
		inv.PaymentMeansCode = change
		if got := invoiceSheet(InvoicePDFData{Invoice: inv, Items: items, Company: sampleCompany()}).giro != ""; got != allowed {
			t.Errorf("Zahlungsart %q: %v", change, got)
		}
	}
}

func TestLogoIsFlattened(t *testing.T) {
	if _, _, err := flatLogo([]byte("<svg xmlns='http://www.w3.org/2000/svg'/>")); err == nil {
		t.Error("SVG angenommen")
	}
	// Ein beschädigtes Logo darf den Beleg nicht verhindern; dann steht der Firmenname dort.
	text := allText(words(t, render(t, domain.LayoutInvoice, defaultSettings(), sampleCompany(), []byte("kaputt")), fontDejaVu))
	if strings.Count(text, "Beispiel Verleih GmbH") < 2 {
		t.Error("Firmenname fehlt")
	}
}

func TestDeliveredQuantityIsUniform(t *testing.T) {
	devices := []Device{{Name: "A", Planned: 5, Packed: 4, Issued: 3, Intact: 1, Damaged: 1, Open: 1}, {Name: "B", Planned: 2, Packed: 2}}
	s := deviceSheet(domain.LayoutDeliveryNote, documentHead{}, devices)
	if len(s.lines) != 1 || s.lines[0].cells[colQuantity] != "3" {
		t.Errorf("Lieferschein: %+v", s.lines)
	}
	s = deviceSheet(domain.LayoutReturnNote, documentHead{}, devices)
	if len(s.lines) != 1 || s.lines[0].cells[colReturned] != "1" || s.lines[0].cells[colDamaged] != "1" || s.lines[0].cells[colOpen] != "1" {
		t.Errorf("Rückgabeschein: %+v", s.lines)
	}
	devices[0].Issued = 0
	if s = deviceSheet(domain.LayoutDeliveryNote, documentHead{}, devices); len(s.lines) != 2 || s.lines[0].cells[colQuantity] != "4" {
		t.Errorf("gepackt: %+v", s.lines)
	}
}
