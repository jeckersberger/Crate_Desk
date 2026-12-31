package application

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// deducted ist ein Abschlag mit frei gewählten Beträgen: Steuersatz, Netto, Steuer.
func deducted(kind, number string, groups ...[3]int64) domain.Deduction {
	id := uuid.New()
	result := domain.Deduction{InvoiceID: &id, InvoiceType: kind, Number: number, Date: "2026-02-01"}
	for _, group := range groups {
		result.Groups = append(result.Groups, domain.VatGroup{Rate: group[0], Net: group[1], Vat: group[2]})
	}
	return result
}

func finalSample(change func(*domain.Invoice), deductions ...domain.Deduction) *domain.Invoice {
	return sampleInvoice(func(i *domain.Invoice) {
		i.InvoiceType, i.InvoiceNumber = domain.InvoiceTypeFinal, "SR-2026-00001"
		if change != nil {
			change(i)
		}
		for n := range deductions {
			deductions[n].TaxRule = i.TaxRule()
		}
		i.Deductions = deductions
	})
}

// finalSamples ergänzt die Steuerfälle der Schlussrechnung und der Gutschrift zu einer Rechnung.
func finalSamples() []sample {
	mixed := func() []domain.Deduction {
		return []domain.Deduction{deducted("partial", "TR-2026-00001", [3]int64{700, 10000, 700}, [3]int64{1900, 18000, 3420}),
			deducted("advance", "AR-2026-00002", [3]int64{1900, 5001, 950}), deducted("credit_note", "GS-2026-00001", [3]int64{1900, -1001, -190})}
	}
	small := func(i *domain.Invoice) { i.Kleinunternehmer = true }
	storno, original := reversalOf(domain.InvoiceTypeFinal, func(i *domain.Invoice) { i.DiscountPct = 750 })
	for _, deduction := range mixed() {
		storno.Deductions = append(storno.Deductions, deduction.Negated())
	}
	credit, corrected := reversalOf(domain.InvoiceTypeInvoice, func(i *domain.Invoice) {
		i.InvoiceType, i.InvoiceNumber, i.CancellationReason = domain.InvoiceTypeCreditNote, "GS-2026-00003", ""
		i.Deductions = []domain.Deduction{{InvoiceType: domain.DeductionRounding, Groups: []domain.VatGroup{{Rate: 1900, Vat: 1}}}}
	})
	return []sample{
		{"schluss", finalSample(nil, mixed()...), standardItems(), nil, "S", "380"},
		{"schluss-rabatt", finalSample(func(i *domain.Invoice) { i.DiscountPct = 333 }, mixed()...), standardItems(), nil, "S", "380"},
		{"schluss-klein", finalSample(small, deducted("partial", "TR-2026-00001", [3]int64{0, 50000, 0})), zeroItems(), nil, "E", "380"},
		{"schluss-rc", finalSample(func(i *domain.Invoice) {
			i.IsReverseCharge, i.CustomerVatID, i.CustomerCountry = true, "ATU12345678", "AT"
		},
			deducted("partial", "TR-2026-00001", [3]int64{0, 50000, 0})), zeroItems(), nil, "AE", "380"},
		{"schluss-null", finalSample(small, deducted("partial", "TR-2026-00001", [3]int64{0, 113168, 0})), zeroItems(), nil, "E", "380"},
		{"schluss-ueberzahlt", finalSample(nil, deducted("partial", "TR-2026-00001", [3]int64{700, 50000, 3500}, [3]int64{1900, 70000, 13300})), standardItems(), nil, "S", "380"},
		{"schluss-storno", storno, negated(standardItems()), original, "S", "384"},
		{"gutschrift-zu-rechnung", credit, standardItems(), corrected, "S", "381"},
	}
}

// Die Steueraufschlüsselung der Schlussrechnung enthält nur die Steuer auf den Rest; die Abschläge
// stehen als Zeilen und als vorausgegangene Rechnungen im XML.
func TestFinalEInvoiceDeductsAdvances(t *testing.T) {
	inv, items := finalSamples()[0].inv, standardItems()
	inv.EInvoiceFormat = einvoice.FormatXRechnung
	if err := errors.Join(validateInvoice(inv), applyInvoiceTotals(inv, items)); err != nil {
		t.Fatal(err)
	}
	document, missing := buildEInvoice(inv, items, sampleIssuer(), nil)
	if len(missing) > 0 {
		t.Fatal(missing)
	}
	service := domain.ServiceTotals(inv, items)
	if document.Totals.Vat != service.Vat-700-3420-950+190 || document.Totals.Net != service.Net-32000 || document.Totals.Payable != inv.TotalGross {
		t.Fatalf("Summen: %+v statt %+v abzüglich Abschläge", document.Totals, service)
	}
	// Das CII-Schema lässt nur einen Bezug zu, sonst lehnt der KoSIT-Validator die Datei ab.
	if len(document.Preceding) != 1 || document.Preceding[0].Date != "2026-02-01" || !strings.Contains(strings.Join(document.Notes, "\n"), "TR-2026-00001 vom 01.02.2026, AR-2026-00002 vom") {
		t.Fatalf("vorausgegangene Rechnungen: %+v, %q", document.Preceding, document.Notes)
	}
	if len(document.Lines) != 7 || document.Lines[3].Net != -10000 || document.Lines[3].Quantity != "-1" || document.Lines[6].Net != 1001 {
		t.Fatalf("Zeilen: %+v", document.Lines)
	}
}

// renderedText setzt einen Beleg mit der Standardgestaltung und liefert seinen Text.
func renderedText(t *testing.T, name string, data InvoicePDFData) string {
	t.Helper()
	data.Company = sampleCompany()
	if err := applyInvoiceTotals(data.Invoice, data.Items); err != nil {
		t.Fatal(err)
	}
	data.Invoice.TaxNote = data.Invoice.TaxNoteFor(domain.InvoiceVatGroups(data.Invoice, data.Items))
	raw, err := renderSheet(invoiceSheet(data), data.Company, sampleSnapshot(defaultSettings(), domain.LayoutInvoice, transparentLogo(t)))
	if err != nil {
		t.Fatal(err)
	}
	if folder := os.Getenv("LAYOUT_SAMPLES"); folder != "" {
		if err := os.WriteFile(filepath.Join(folder, name+".pdf"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found := words(t, raw, fontDejaVu)
	if problems := overlaps(found); len(problems) > 0 {
		t.Errorf("%s: %q", name, problems)
	}
	return allText(found)
}

func TestFinalInvoicePDF(t *testing.T) {
	all := finalSamples()
	finalized := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for _, sample := range all {
		sample.inv.Status, sample.inv.FinalizedAt = domain.StatusFinalized, &finalized
	}
	for _, tt := range []struct {
		sample sample
		texts  []string
		absent string
	}{
		{all[0], []string{"Schlussrechnung", "SR-2026-00001", "TR-2026-00001", "01.02.2026", "AR-2026-00002", "GS-2026-00001", "Restbetrag", "180,00", "34,20", "Bitte überweisen Sie den Restbetrag"}, "Kleinunternehmer"},
		{all[2], []string{"TR-2026-00001", "Restbetrag", "§ 19 UStG"}, "darin netto"},
		{all[4], []string{"Restbetrag", "vollständig berechnet"}, "Bitte überweisen"},
		{all[5], []string{"Restbetrag", "höher als die Leistung"}, "Bitte überweisen"},
	} {
		text := renderedText(t, tt.sample.name, InvoicePDFData{Invoice: tt.sample.inv, Items: tt.sample.items})
		for _, part := range tt.texts {
			if !strings.Contains(squeezed(text), squeezed(part)) {
				t.Errorf("%s: %q fehlt in\n%s", tt.sample.name, part, text)
			}
		}
		if strings.Contains(squeezed(text), squeezed(tt.absent)) {
			t.Errorf("%s: %q darf nicht erscheinen", tt.sample.name, tt.absent)
		}
	}
	credit := all[7]
	text := renderedText(t, credit.name, InvoicePDFData{Invoice: credit.inv, Items: credit.items, OriginalNumber: credit.original.InvoiceNumber, OriginalDate: credit.original.InvoiceDate})
	if !strings.Contains(squeezed(text), "RE-2026-00041vom01.03.2026") || strings.Contains(text, "Bereits berechnet") {
		t.Errorf("Gutschrift nennt die Rechnung nicht:\n%s", text)
	}
	// Viele Abschläge laufen über den Seitenumbruch, ohne dass etwas verloren geht.
	many := finalSample(nil)
	for range 45 {
		many.Deductions = append(many.Deductions, deducted("partial", "TR-2026-00077", [3]int64{700, 100, 7}, [3]int64{1900, 100, 19}))
	}
	if text := renderedText(t, "schluss-viele", InvoicePDFData{Invoice: many, Items: standardItems()}); strings.Count(text, "TR-2026-00077") != 45 {
		t.Errorf("%d von 45 Abschlägen im PDF", strings.Count(text, "TR-2026-00077"))
	}
}
