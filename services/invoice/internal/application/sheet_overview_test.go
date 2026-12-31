package application

import (
	"slices"
	"strings"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func rental(description, category string, quantity int64, price, discount int64, days int64) sheetLine {
	usage := domain.Usage{Section: domain.SectionRental, Category: category, Duration: domain.Whole(days), DurationUnit: "Tage"}
	line := domain.Line{Quantity: domain.Whole(quantity), UnitPrice: price, DiscountPct: discount}
	return pricedLine(wording{}, description, "Stück", usage, line, 1900)
}

func surveyed(lines []sheetLine, known domain.LayoutContext, change func(*domain.LayoutContent)) overview {
	content := defaultContent(domain.LayoutQuote)
	if change != nil {
		change(&content)
	}
	return survey(&sheet{priced: true, lines: lines}, &domain.LayoutSnapshot{Content: content, Context: known})
}

func labels(entries []piece) string {
	var found []string
	for _, entry := range entries {
		found = append(found, entry.label+"="+entry.value)
	}
	return strings.Join(found, "|")
}

func TestMainPeriodStandsOnceAtTheTop(t *testing.T) {
	lines := []sheetLine{
		rental("Box, Miete 01.05.2026 bis 03.05.2026\nmit Stativ", "", 1, 1000, 0, 3),
		rental("Pult, Miete 01.05.2026 bis 03.05.2026", "", 1, 1000, 0, 3),
		rental("Nebel, Miete 02.05.2026, 08:00 Uhr bis 02.05.2026, 18:00 Uhr", "", 1, 1000, 0, 1),
	}
	view := surveyed(lines, domain.LayoutContext{RentalStart: "2026-04-30", RentalEnd: "2026-05-04"}, nil)
	if view.from != "01.05.2026" || view.until != "03.05.2026" || view.duration != "3 Tage" {
		t.Errorf("Kopf: %q %q %q", view.from, view.until, view.duration)
	}
	if view.lines[0].description != "Box\nmit Stativ" || view.lines[1].description != "Pult" || !strings.Contains(view.lines[2].description, "18:00 Uhr") {
		t.Errorf("Zeiträume: %q", []string{view.lines[0].description, view.lines[1].description, view.lines[2].description})
	}
	if view.lines[0].duration != "" || view.lines[2].duration != "1 Tag" {
		t.Error("nur die abweichende Dauer gehört an die Position")
	}
	if lines[0].duration == "" || !strings.Contains(lines[0].description, "Miete") {
		t.Error("der Beleg selbst wurde verändert")
	}
	off := surveyed(lines, domain.LayoutContext{}, func(content *domain.LayoutContent) { content.Options[optRentalPeriod] = false })
	if off.from != "" || off.lines[0].duration != "3 Tage" || !strings.Contains(off.lines[0].description, "Miete") {
		t.Error("ausgeschaltet muss der Zeitraum an der Position bleiben")
	}
}

func TestEnglishPeriodAndProjectFallback(t *testing.T) {
	view := overview{lines: []sheetLine{rental("Box, rental 1 May 2026, 08:00 to 3 May 2026, 18:00", "", 1, 1, 0, 1)}}
	view.period(inLanguage("en"), domain.LayoutContext{})
	if view.from != "1 May 2026, 08:00" || view.until != "3 May 2026, 18:00" || view.lines[0].description != "Box" {
		t.Errorf("%q %q %q", view.from, view.until, view.lines[0].description)
	}
	view = overview{lines: []sheetLine{rental("Box", "", 1, 1, 0, 2)}}
	view.period(wording{}, domain.LayoutContext{RentalStart: "2026-05-01", RentalEnd: "2026-05-02"})
	if view.from != "01.05.2026" || view.until != "02.05.2026" {
		t.Errorf("Projektzeitraum fehlt: %q %q", view.from, view.until)
	}
}

func TestHeadingsFollowCategories(t *testing.T) {
	titles := func(lines []sheetLine, change func(*domain.LayoutContent)) []string {
		var found []string
		for _, line := range surveyed(lines, domain.LayoutContext{}, change).lines {
			found = append(found, line.heading)
		}
		return found
	}
	staff := pricedLine(wording{}, "Technik", "Personen", domain.Usage{Section: domain.SectionStaff}, domain.Line{Quantity: domain.Whole(1), UnitPrice: 100}, 1900)
	mixed := []sheetLine{rental("Box", "Tontechnik", 1, 100, 0, 1), rental("Kabel", "", 1, 100, 0, 1), staff}
	if got := titles(mixed, nil); !slices.Equal(got, []string{"Tontechnik", "Mietgeräte", "Personal"}) {
		t.Error(got)
	}
	if got := titles(mixed, func(content *domain.LayoutContent) { content.Options[optCategories] = false }); !slices.Equal(got, []string{"Mietgeräte", "Mietgeräte", "Personal"}) {
		t.Error(got)
	}
	if got := titles([]sheetLine{rental("Box", "", 1, 100, 0, 1), rental("Pult", "", 1, 100, 0, 1)}, nil); !slices.Equal(got, []string{"", ""}) {
		t.Error("eine einzige Überschrift ist überflüssig:", got)
	}
}

func TestSharedDiscountMovesToTheSummary(t *testing.T) {
	lines := []sheetLine{rental("Box", "", 3, 3333, 1500, 1), rental("Pult", "", 1, 9999, 1500, 1), rental("Kabel", "", 5, 0, 0, 1)}
	view := surveyed(lines, domain.LayoutContext{}, nil)
	if got := labels(view.sums); got != "Mietgeräte=199,98 EUR|abzgl. 15 % Rabatt auf Mietgeräte=-29,99 EUR" && got != "Mietgeräte=199,98 EUR|abzgl. 15 % Rabatt auf Mietgeräte=-30,00 EUR" {
		t.Error(got)
	}
	if view.lines[0].discount != "" || view.lines[0].cells[colTotal] != "99,99 EUR" || lines[0].cells[colTotal] == "99,99 EUR" {
		t.Errorf("Zeilen: %q, vorher %q", view.lines[0].cells[colTotal], lines[0].cells[colTotal])
	}
	if view.lines[2].cells[colTotal] != "" || view.lines[2].cells[colUnitPrice] != "" {
		t.Error("enthaltene Position zeigt einen Preis")
	}
	lines[1] = rental("Pult", "", 1, 9999, 1000, 1)
	if mixed := surveyed(lines, domain.LayoutContext{}, nil); len(mixed.sums) != 0 || mixed.lines[0].discount == "" {
		t.Error("verschiedene Rabatte gehören an die Position")
	}
	lines[1] = rental("Pult", "", 1, 9999, 1500, 1)
	column := func(content *domain.LayoutContent) {
		for i := range content.Columns {
			content.Columns[i].Visible = true
		}
	}
	if shown := surveyed(lines, domain.LayoutContext{}, column); len(shown.sums) != 0 || shown.lines[0].discount == "" {
		t.Error("mit Rabattspalte bleibt der Rabatt an der Position")
	}
}

func TestSectionSumsAddUp(t *testing.T) {
	q, items := exampleQuote(wording{}, false)
	s := quoteSheet(QuotePDFData{Quote: q, Items: items, Company: sampleCompany()})
	var net int64
	for _, line := range survey(s, sampleSnapshot(defaultSettings(), domain.LayoutQuote, nil)).lines {
		net += line.net
	}
	if net != q.TotalNet {
		t.Errorf("Summe der Abschnitte %d, Netto %d", net, q.TotalNet)
	}
}

func TestLoadIsRoundedAndMarkedWhenIncomplete(t *testing.T) {
	got := wording{}.load(domain.LayoutContext{WeightGrams: 128_460, WeightComplete: true, VolumeLitres: 1244})
	if got[0][1] != "128,5 kg" || got[1][1] != "mindestens 1,24 m³" {
		t.Error(got)
	}
	if empty := (wording{}).load(domain.LayoutContext{}); empty[0][1] != "" || empty[1][1] != "" {
		t.Error(empty)
	}
}
