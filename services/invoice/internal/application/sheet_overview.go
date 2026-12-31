package application

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// overview ist, was für den ganzen Beleg gilt und deshalb nur einmal gedruckt wird:
// Mietzeitraum und Mietdauer oben, Summen je Abschnitt und der Materialrabatt unten.
type overview struct {
	from, until, duration string
	lines                 []sheetLine
	sums                  []piece
	rate                  int64 // häufigster Steuersatz; andere stehen an der Position
}

var sectionTitles = map[string]string{
	domain.SectionRental: "Mietgeräte", domain.SectionConsumable: "Verbrauchsmaterial", domain.SectionStaff: "Personal",
	domain.SectionTransport: "Transport", domain.SectionOther: "Weitere Leistungen",
}

// periodPatterns finden den Mietzeitraum, den Oberfläche und Webshop an den Artikel schreiben.
var periodPatterns = map[string]*regexp.Regexp{
	"":   regexp.MustCompile(`, Miete (\d{2}\.\d{2}\.\d{4}(?:, \d{2}:\d{2} Uhr)?) bis (\d{2}\.\d{2}\.\d{4}(?:, \d{2}:\d{2} Uhr)?)`),
	"en": regexp.MustCompile(`, rental (\d{1,2} [A-Z][a-z]{2} \d{4}(?:, \d{2}:\d{2})?) to (\d{1,2} [A-Z][a-z]{2} \d{4}(?:, \d{2}:\d{2})?)`),
}

func periodPattern(code string) *regexp.Regexp {
	if pattern := periodPatterns[code]; pattern != nil {
		return pattern
	}
	return periodPatterns[""]
}

// mostCommon liefert den häufigsten nicht leeren Wert, bei Gleichstand den ersten.
func mostCommon(values []string) string {
	count, best := map[string]int{}, ""
	for _, value := range values {
		if value != "" {
			count[value]++
		}
	}
	for _, value := range values {
		if value != "" && (best == "" || count[value] > count[best]) {
			best = value
		}
	}
	return best
}

func usualRate(lines []sheetLine) int64 {
	count, best := map[int64]int{}, int64(0)
	for _, line := range lines {
		if count[line.rate]++; count[line.rate] > count[best] {
			best = line.rate
		}
	}
	return best
}

func survey(s *sheet, snapshot *domain.LayoutSnapshot) overview {
	on := func(option string) bool { return snapshot.Content.Options[option] }
	view := overview{lines: slices.Clone(s.lines)}
	if on(optRentalPeriod) {
		view.period(s.words, snapshot.Context)
	}
	view.headings(on(optCategories))
	if s.priced {
		view.rate = usualRate(view.lines)
		showsDiscount := slices.ContainsFunc(snapshot.Content.Columns, func(column domain.LayoutColumn) bool { return column.Key == colDiscount && column.Visible })
		view.sumUp(s.words, !showsDiscount && view.sharedDiscount())
	}
	return view
}

// period nimmt Zeitraum und Dauer, die für die meisten Mietgeräte gelten, nach oben. Nur
// abweichende Angaben bleiben an ihrer Position stehen.
func (o *overview) period(w wording, known domain.LayoutContext) {
	pattern := periodPattern(w.code)
	periods, durations := make([]string, len(o.lines)), make([]string, len(o.lines))
	for i, line := range o.lines {
		if line.usage.Section == domain.SectionRental || line.usage.Section == "" {
			periods[i] = pattern.FindString(line.description)
		}
		if line.usage.Section == domain.SectionRental {
			durations[i] = line.duration
		}
	}
	if common := mostCommon(periods); common != "" {
		bounds := pattern.FindStringSubmatch(common)
		o.from, o.until = bounds[1], bounds[2]
		for i := range o.lines {
			if periods[i] == common {
				o.lines[i].description = strings.Replace(o.lines[i].description, common, "", 1)
			}
		}
	} else {
		o.from, o.until = w.moment(known.RentalStart), w.moment(known.RentalEnd)
	}
	o.duration = mostCommon(durations)
	for i := range o.lines {
		if durations[i] == o.duration {
			o.lines[i].duration = ""
		}
	}
}

// headings gibt jeder Position ihre Überschrift; ohne Unterschied bleiben alle leer.
func (o *overview) headings(categories bool) {
	needed := false
	for i := range o.lines {
		line := &o.lines[i]
		line.heading = sectionTitles[line.section]
		if categories && line.usage.Category != "" {
			line.heading, needed = line.usage.Category, true
		}
		needed = needed || line.heading != o.lines[0].heading
	}
	if !needed {
		for i := range o.lines {
			o.lines[i].heading = ""
		}
	}
}

// sharedDiscount meldet, ob alle Mietgeräte mit Preis denselben Rabatt haben. Dann stehen sie
// mit vollem Preis in der Liste und der Rabatt einmal in der Zusammenfassung.
func (o *overview) sharedDiscount() bool {
	count, shared := 0, ""
	for _, line := range o.lines {
		if line.section != domain.SectionRental || line.gross == 0 {
			continue
		}
		if line.discount == "" || count > 0 && line.discount != shared {
			return false
		}
		count, shared = count+1, line.discount
	}
	return count > 1
}

func (o *overview) sumUp(w wording, shared bool) {
	discount, before, net := "", map[string]int64{}, map[string]int64{}
	for i := range o.lines {
		line := &o.lines[i]
		amount := line.net
		if shared && line.section == domain.SectionRental && line.gross != 0 {
			discount, amount = line.discount, line.gross
			line.discount, line.cells = "", cloneCells(line.cells)
			line.cells[colTotal] = w.money(line.gross)
		}
		before[line.section] += amount
		net[line.section] += line.net
	}
	if len(before) < 2 && !shared {
		return
	}
	for _, section := range domain.Sections {
		sum, ok := before[section]
		if !ok {
			continue
		}
		title := w.say(sectionTitles[section])
		o.sums = append(o.sums, piece{label: title, value: w.money(sum)})
		if shared && section == domain.SectionRental {
			o.sums = append(o.sums, piece{label: w.sayf("abzgl. %s Rabatt auf Mietgeräte", discount), value: w.money(net[section] - sum)})
		}
	}
}

func cloneCells(cells map[string]string) map[string]string {
	result := make(map[string]string, len(cells))
	for key, value := range cells {
		result[key] = value
	}
	return result
}

// facts nennt Mietzeitraum und Mietdauer für den Kopf des Belegs.
func (o overview) facts(w wording) [][2]string {
	period := cmp.Or(o.from, o.until)
	if o.from != "" && o.until != "" && o.from != o.until {
		period = w.sayf("%s bis %s", o.from, o.until)
	}
	return [][2]string{{"Mietzeitraum", period}, {"Mietdauer", o.duration}}
}
