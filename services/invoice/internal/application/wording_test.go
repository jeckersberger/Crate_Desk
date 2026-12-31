package application

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

var (
	// Dateien, deren Texte alle auf Belegen oder in E-Mails an Kunden stehen, und einzelne
	// Funktionen aus anderen Dateien.
	wordingSources   = []string{"sheet.go", "sheet_blocks.go", "sheet_body.go", "sheet_cover.go", "sheet_deposit.go", "sheet_documents.go", "sheet_overview.go", "sheet_sample.go", "email_integration.go", "layout_defaults.go"}
	wordingFunctions = map[string][]string{"pdf_service.go": {"invoiceTitle", "dunningTitle", "dunningText"}, "einvoice_build.go": {"paymentTerms"}}
	wordingCalls     = []string{"dunning_service.go", "document_service.go", "invoice_credit.go", "invoice_lifecycle.go", "invoice_partial.go", "invoice_reversal.go", "pdf_archive.go", "pdf_service.go", "quote_portal.go", "quote_service.go", "wording.go"}
	// Technische Werte und die erfundenen Beispieldaten.
	noWording = regexp.MustCompile(`^(#|<!DOCTYPE|[a-z_0-9/.:-]+$|SN-|RE$|TR$|ST$|AN$|AB$|LS$|RS$|KQ$|PNG$|K-|P$|Musterkunde|z\. Hd\.|Stadthalle|decode |2006)|%w`)
	twoLetter = regexp.MustCompile(`\p{L}{2}`)
	verb      = regexp.MustCompile(`%(%|\w)`)
)

// sourceTexts liest alle festen Texte, die auf Belegen landen, aus dem Quelltext.
func sourceTexts(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	parse := func(name string) *ast.File {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	collect := func(name string, node ast.Node) {
		ast.Inspect(node, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.ImportSpec, *ast.StructType:
				return false
			case *ast.CallExpr: // Suchmuster werden nie gedruckt
				if selector, ok := value.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "MustCompile" {
					return false
				}
			case *ast.BasicLit:
				if text, err := strconv.Unquote(value.Value); err == nil && value.Kind == token.STRING && twoLetter.MatchString(verb.ReplaceAllString(text, "")) && !noWording.MatchString(text) {
					found[text] = name
				}
			}
			return true
		})
	}
	for _, name := range wordingSources {
		collect(name, parse(name))
	}
	for name, functions := range wordingFunctions {
		for _, declaration := range parse(name).Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok && slices.Contains(functions, function.Name.Name) {
				collect(name, function)
			}
		}
	}
	for _, name := range wordingCalls {
		ast.Inspect(parse(name), func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok && len(call.Args) > 0 {
				if selector, ok := call.Fun.(*ast.SelectorExpr); ok && (selector.Sel.Name == "say" || selector.Sel.Name == "sayf") {
					if literal, ok := call.Args[0].(*ast.BasicLit); ok {
						collect(name, literal)
					}
				}
			}
			return true
		})
	}
	return found
}

func TestDocumentWordingIsComplete(t *testing.T) {
	needed := sourceTexts(t)
	if len(needed) < 120 {
		t.Fatalf("nur %d Texte im Quelltext gefunden", len(needed))
	}
	for _, label := range columnLabels {
		needed[label] = "layout_rules.go"
	}
	for _, kind := range []string{domain.LayoutDeliveryNote, domain.LayoutReturnNote, domain.LayoutOrderConfirmation} {
		needed[layoutLabels[kind]] = "layout_rules.go"
	}
	for _, text := range []string{defaultIntro, defaultOutro, domain.NoteSmallBusiness, domain.NoteReverseCharge, domain.NoteThirdCountry, "Set", "pauschal"} {
		needed[text] = "Vorgaben"
	}
	for _, category := range []string{einvoice.TaxZero, einvoice.TaxExport, einvoice.TaxIntraCommunity, einvoice.TaxOutsideScope} {
		needed[(&domain.Invoice{EInvoiceData: domain.EInvoiceData{TaxExemptionCategory: category}}).Treatment(0).Note] = "einvoice.go"
	}
	for code, texts := range wordings {
		for text, source := range needed {
			if texts[text] == "" {
				t.Errorf("%s: %s fehlt: %q", code, source, text)
			}
		}
		for text, translated := range texts {
			if !slices.Equal(verb.FindAllString(text, -1), verb.FindAllString(translated, -1)) {
				t.Errorf("%s: andere Platzhalter: %q", code, text)
			}
		}
	}
}

// Kein Beleg in einer anderen Sprache darf deutsche Reste enthalten.
func TestDocumentsRenderInEveryLanguage(t *testing.T) {
	german := regexp.MustCompile(`(?i)\b(rechnung|angebot|menge|gesamt|betrag|seite|datum|bis|vom|und|der|die|das|wir|bitte|kunde|einheit|stück|tage|unterschrift|mahnung|zurück|offen|telefon)\b`)
	for _, language := range documentLanguages[1:] {
		for _, kind := range domain.LayoutTypes {
			settings := defaultSettings()
			for option := range settings.Documents[kind].Content.Options {
				settings.Documents[kind].Content.Options[option] = true
			}
			company := sampleCompany()
			snapshot := sampleSnapshot(settings, kind, nil)
			snapshot.Style, snapshot.Content = inLanguage(language.Key).layout(snapshot.Style, snapshot.Content)
			snapshot.Context.DeliveryAddress = ""
			raw, err := renderSheet(sampleSheet(kind, language.Key, company), company, snapshot)
			if err != nil {
				t.Fatal(err)
			}
			saveSample(t, language.Key+"_"+kind, raw)
			found := words(t, raw, fontDejaVu)
			if left := german.FindAllString(allText(found), -1); len(left) > 0 {
				t.Errorf("%s %s: deutsche Reste %q", language.Key, kind, left)
			}
			if problems := overlaps(found); len(problems) > 0 {
				t.Errorf("%s %s: Überdeckung %q", language.Key, kind, problems)
			}
		}
	}
}

func TestEnglishNumbersAndDates(t *testing.T) {
	w := inLanguage("en")
	for got, want := range map[string]string{
		w.money(123456789): "1,234,567.89 EUR", w.percent(1900): "19%", w.percent(550): "5.5%", w.date("2026-03-01"): "1 Mar 2026",
		w.moment("2026-03-01T18:30"): "1 Mar 2026, 18:30", w.moment("2026-03-01"): "1 Mar 2026", w.quantity(domain.Whole(2)): "2",
		wording{}.money(123456): "1.234,56 EUR", wording{}.percent(1900): "19 %", wording{}.date("2026-03-01"): "01.03.2026",
	} {
		if strings.ReplaceAll(got, "\u00a0", " ") != want {
			t.Errorf("%q statt %q", got, want)
		}
	}
}

func TestOwnTextsAreTranslated(t *testing.T) {
	settings := defaultSettings()
	document := settings.Documents[domain.LayoutInvoice]
	document.Content.Closing = "Danke, {{kunde}}!"
	settings.Documents[domain.LayoutInvoice] = document
	settings.Style.Footer = []string{"Mitglied im Fachverband"}
	settings.Translations = map[string]map[string]string{"en": {"Danke, {{kunde}}!": " Thank you, {{kunde}}! ", "Mitglied im Fachverband": "Member of the trade association", "Steht nirgends": "Unused", "Menge": ""}}
	if err := validateSettings(&settings); err != nil {
		t.Fatal(err)
	}
	if left := settings.Translations["en"]; len(left) != 2 {
		t.Errorf("Übersetzungen nicht aufgeräumt: %q", left)
	}
	style, content := resolveLayout(settings, domain.LayoutInvoice)
	w := wording{code: "en", own: settings.Translations["en"]}
	english, translated := w.layout(style, content)
	if translated.Closing != "Thank you, {{kunde}}!" || english.Footer[0] != "Member of the trade association" || translated.Columns[3].Label != "Item" {
		t.Errorf("nicht übersetzt: %q %q %q", translated.Closing, english.Footer, translated.Columns[3].Label)
	}
	if content.Closing != "Danke, {{kunde}}!" || style.Footer[0] != "Mitglied im Fachverband" || content.Columns[3].Label != "Artikel" {
		t.Error("die Vorlage selbst wurde verändert")
	}
	for name, texts := range map[string]map[string]map[string]string{
		"unbekannte Sprache":      {"xx": {"Danke, {{kunde}}!": "x"}},
		"Deutsch":                 {"de": {"Danke, {{kunde}}!": "x"}},
		"unbekannter Platzhalter": {"en": {"Danke, {{kunde}}!": "Thanks {{nobody}}"}},
		"zu lang":                 {"en": {"Artikel": strings.Repeat("x", maxColumnLabel+1)}},
		"mehrzeilige Spalte":      {"en": {"Artikel": "a\nb"}},
	} {
		settings.Translations = texts
		if validateSettings(&settings) == nil {
			t.Errorf("%s angenommen", name)
		}
	}
}

func TestEmailsFollowTheDocumentLanguage(t *testing.T) {
	inv := sampleInvoice(func(inv *domain.Invoice) { inv.Language = "en" })
	html, err := RenderInvoiceEmailHTML(inv, "Beispiel Verleih GmbH")
	if err != nil {
		t.Fatal(err)
	}
	reminder, err := RenderDunningEmailHTML(inv, &domain.DunningEntry{Level: domain.DunningLevelReminder, FeeCents: 500, CreatedAt: time.Now()}, "Beispiel Verleih GmbH")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`lang="en"`, "Dear ", "Please find attached: Invoice", "Kind regards"} {
		if !strings.Contains(html, part) {
			t.Errorf("%q fehlt", part)
		}
	}
	for _, part := range []string{"Guten Tag", "Rechnung", "Betrag", "Mahn", "Grüßen", "Anhang"} {
		if strings.Contains(html, part) || strings.Contains(reminder, part) {
			t.Errorf("deutscher Rest %q", part)
		}
	}
}
