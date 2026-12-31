package receipt

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const dayLayout = "2006-01-02"

var (
	dottedDate = regexp.MustCompile(`(\d{1,2})[.,] ?(\d{1,2})[.,] ?(20\d{2}|\d{2})`)
	isoDate    = regexp.MustCompile(`(20\d{2})-(\d{2})-(\d{2})`)
	slashDate  = regexp.MustCompile(`(\d{1,2})/(\d{1,2})/(20\d{2})`)
	wordDate   = regexp.MustCompile(`(\d{1,2})\.? ?[‚'’,]?(` + monthNames + `)[a-zä]*\.?,? ?(20\d{2})`)
	usDate     = regexp.MustCompile(`(` + monthNames + `)[a-z]*\.? (\d{1,2})(?:st|nd|rd|th)?,? (20\d{2})`)
	clock      = regexp.MustCompile(`^[ ,-]*(um )?\d{1,2}[:.]\d{2}`)

	bestDate = regexp.MustCompile(`rechnungsdatum|belegdatum|ausstellungsdatum|datum der rechnung|invoice date|date of issue|issue date|kaufdatum`)
	goodDate = regexp.MustCompile(`^\s*[a-zäöüß][a-zäöüß .-]{2,30}, ?(den )?$|\bdatum\b|\bdate\b|\bden\b|rechnung.{0,30}\bvom\b`)
	dueDate  = regexp.MustCompile(`fällig|zahlbar|zu zahlen bis|zahlungsziel|date due|due date|\bdue\b|bis zum|bis spätestens|abgebucht|buchen wir|ziehen wir|lastschrift|eingezogen|einzug|wird am`)
	badDate  = regexp.MustCompile(`liefer|leistung|bestell|auftrag|zeitraum|\bvon\b|\bbis\b|\bam\b|\bvom\b|geboren|gültig|angebot|mahnung|skonto|storno|seit|order|period|service`)

	dueDays     = regexp.MustCompile(`(?:innerhalb|binnen|zahlungsziel|zahlbar|within|net)[^\n\d]{0,30}(\d{1,3}) ?(?:kalender|werk)?(?:tage|days)`)
	dueDaysNet  = regexp.MustCompile(`(\d{1,3}) ?tagen? (?:rein )?(?:netto|ohne abzug)`)
	alreadyPaid = regexp.MustCompile(`amount paid|bereits bezahlt|betrag dankend erhalten|zahlung erfolgt|wurde bezahlt|dankend erhalten|paid with`)
)

// Der März steht auch als „Maerz“ oder „March“ auf Belegen.
const monthNames = `jan|feb|m\pL{1,2}r|apr|mai|may|jun|jul|aug|sep|okt|oct|nov|dez|dec`

var months = map[string]int{"jan": 1, "feb": 2, "apr": 4, "mai": 5, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "okt": 10, "oct": 10, "nov": 11, "dez": 12, "dec": 12}

type date struct {
	line, start, end int
	day              time.Time
	score            int
	due              bool
}

// dates sammelt alle Tage und bewertet sie nach den Wörtern davor oder darüber.
func (p *page) dates() []date {
	var found []date
	for i, text := range p.lower {
		var here []date
		add := func(pattern *regexp.Regexp, order [3]int) {
			for _, at := range pattern.FindAllStringSubmatchIndex(text, -1) {
				if at[0] > 0 && text[at[0]-1] >= '0' && text[at[0]-1] <= '9' || at[1] < len(text) && text[at[1]] >= '0' && text[at[1]] <= '9' {
					continue
				}
				part := func(n int) int {
					value := text[at[2*n]:at[2*n+1]]
					if month, ok := months[value]; ok {
						return month
					}
					if value[0] == 'm' {
						return 3
					}
					number, _ := strconv.Atoi(value)
					return number
				}
				year, month, day := part(order[0]), part(order[1]), part(order[2])
				if year < 100 {
					year += 2000
				}
				value := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
				if value.Day() != day || int(value.Month()) != month || year < 2000 {
					continue
				}
				here = append(here, date{line: i, start: at[0], end: at[1], day: value})
			}
		}
		add(dottedDate, [3]int{3, 2, 1})
		add(isoDate, [3]int{1, 2, 3})
		add(slashDate, [3]int{3, 2, 1})
		add(wordDate, [3]int{3, 2, 1})
		add(usDate, [3]int{3, 1, 2})
		slices.SortFunc(here, func(a, b date) int { return a.start - b.start })
		for n := range here {
			from := 0
			if n > 0 {
				from = here[n-1].end
			}
			p.scoreDate(&here[n], text[from:here[n].start])
		}
		found = append(found, here...)
	}
	return found
}

func (p *page) scoreDate(d *date, before string) {
	if p.rateDate(d, before); d.score == 2 && d.line > 0 && (strings.TrimSpace(before) == "" || strings.HasSuffix(before, "  ")) {
		p.rateDate(d, p.heading(d.line, d.start, d.end)) // Die Überschrift steht über dem Datum.
	}
}

func (p *page) rateDate(d *date, label string) {
	switch {
	case bestDate.MatchString(label):
		d.score = 5
	case dueDate.MatchString(label):
		d.due = true
	case badDate.MatchString(label) && !goodDate.MatchString(label):
		d.score = 1
	case goodDate.MatchString(label), clock.MatchString(p.lower[d.line][d.end:]):
		d.score = 4
	default:
		d.score = 2
	}
}

// heading liefert das Wort der Zeile darüber, das in derselben Spalte steht.
func (p *page) heading(line, start, end int) string {
	from, to := p.columns(line, start, end)
	above := []rune(p.lower[line-1])
	if from >= len(above) {
		return ""
	}
	left, right := from, min(to, len(above))
	for left > 0 && !(above[left-1] == ' ' && (left < 2 || above[left-2] == ' ')) {
		left--
	}
	for right < len(above) && !(above[right] == ' ' && right+1 < len(above) && above[right+1] == ' ') {
		right++
	}
	return string(above[left:right])
}

func (p *page) readDates(r *Result, today time.Time) {
	found := p.dates()
	var best *date
	rivals := false
	for i := range found {
		d := &found[i]
		if d.due || d.day.After(today.AddDate(0, 0, 1)) {
			continue
		}
		switch {
		case best == nil || d.score > best.score:
			best, rivals = d, false
		case d.score == best.score && !d.day.Equal(best.day):
			rivals = true
		}
	}
	if best == nil {
		// Manche Rechnungen nennen nur einen Tag, an dem sie zugleich fällig sind.
		r.unsure("expense_date")
		return
	}
	r.ExpenseDate = best.day.Format(dayLayout)
	if rivals || best.score < 4 || !p.legible(best.line, best.start, best.end) || best.day.Before(today.AddDate(-1, 0, 0)) {
		r.unsure("expense_date")
	}
	if r.PaymentMethod == "cash" || r.PaymentMethod == "card" || alreadyPaid.MatchString(p.all) {
		if !best.day.After(today) {
			r.PaidDate = r.ExpenseDate
		}
		return
	}
	p.readDue(r, found, best.day)
}

func (p *page) readDue(r *Result, found []date, issued time.Time) {
	for _, d := range found {
		if d.due && !d.day.Before(issued) && d.day.Before(issued.AddDate(1, 0, 0)) {
			r.DueDate = d.day.Format(dayLayout)
			if !p.legible(d.line, d.start, d.end) || notTax.MatchString(p.lower[d.line]) {
				r.unsure("due_date")
			}
			return
		}
	}
	matches := append(dueDaysNet.FindAllStringSubmatch(p.all, -1), dueDays.FindAllStringSubmatch(p.all, -1)...)
	if len(matches) == 0 {
		return
	}
	days, _ := strconv.Atoi(matches[0][1])
	r.DueDate = issued.AddDate(0, 0, days).Format(dayLayout)
	if slices.ContainsFunc(matches, func(m []string) bool { return m[1] != matches[0][1] }) || p.scanned || slices.Contains(r.Unsure, "expense_date") {
		r.unsure("due_date")
	}
}
