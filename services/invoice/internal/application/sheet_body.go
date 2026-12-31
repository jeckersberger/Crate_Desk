package application

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const (
	bodyGap  = 3.5
	giroSize = 28.0
)

// body schreibt alles unterhalb des Adressfensters.
func (c *canvas) body(snapshot *domain.LayoutSnapshot) {
	cover := c.on(optCover)
	if cover {
		c.addresses(snapshot.Context)
	}
	title := c.sheet.title
	if c.sheet.number != "" && !c.sheet.draft {
		title += " " + c.sheet.number
	}
	c.block(sheetLeft, sheetWidth, title, c.baseSize+5.5, true, c.accentText(), 1)
	c.paragraph(c.sheet.subject, true, 1)
	c.y += 1.5
	for _, block := range append(c.spilled, c.blocksAt(domain.SlotBelowTitle)...) {
		c.bodyBlock(block, snapshot)
	}
	if cover {
		c.cover(snapshot)
	} else {
		c.paragraph(expand(c.content.Intro, c.values), false, bodyGap)
		for _, text := range c.sheet.intro {
			c.paragraph(text, false, bodyGap)
		}
	}
	c.texts("before_items")
	c.demand()
	if len(c.content.Columns) > 0 {
		c.table()
	}
	c.totals()
	for _, block := range c.blocksAt(domain.SlotBelowTotals) {
		c.bodyBlock(block, snapshot)
	}
	c.payment()
	if !cover {
		for _, text := range c.sheet.notes {
			c.paragraph(text, false, bodyGap)
		}
	}
	c.paragraph(expand(c.content.Closing, c.values), false, bodyGap)
	c.texts("after_totals")
	c.signature()
	c.bottomTexts()
	if c.has("last_page") {
		c.newPage()
		c.texts("last_page")
	}
	if c.sheet.appendix != "" {
		c.newPage()
		c.paragraph(c.sheet.words.say("Allgemeine Geschäftsbedingungen"), true, 2)
		c.block(sheetLeft, sheetWidth, c.sheet.appendix, max(7, c.baseSize-1.5), false, black, 0)
	}
}

// bodyBlock setzt einen Pflichtblock in den Text, umbruchsicher Zeile für Zeile.
func (c *canvas) bodyBlock(block string, snapshot *domain.LayoutSnapshot) {
	entries := c.pieces(block, snapshot)
	if len(entries) == 0 {
		return
	}
	height := lineHeight(c.baseSize)
	for _, entry := range entries {
		if entry.label == "" {
			c.block(sheetLeft, sheetWidth, entry.value, c.baseSize, entry.bold, black, 0)
			continue
		}
		label := c.font.clean(entry.label)
		for i, row := range c.wrap(entry.value, sheetWidth-42, c.baseSize, false) {
			c.ensure(height)
			if i == 0 {
				c.row(sheetLeft, c.y, 40, label, "L", c.baseSize, false, grey)
			}
			c.row(sheetLeft+42, c.y, sheetWidth-42, row, "L", c.baseSize, false, black)
			c.y += height
		}
	}
	c.y += bodyGap
}

func (c *canvas) has(position string) bool {
	return slices.ContainsFunc(c.content.Texts, func(text domain.LayoutText) bool { return text.Enabled && text.Position == position })
}

func (c *canvas) texts(position string) {
	for _, text := range c.content.Texts {
		if text.Enabled && text.Position == position {
			if title := expand(text.Title, c.values); title != "" {
				c.ensure(2 * lineHeight(c.baseSize+1)) // Überschrift nie allein am Seitenende
				c.block(sheetLeft, sheetWidth, title, c.baseSize+1, true, black, 0.5)
			}
			c.paragraph(expand(text.Text, c.values), false, bodyGap)
		}
	}
}

// bottomTexts schiebt die Blöcke "unten auf der letzten Seite" direkt über die Fußzeile.
func (c *canvas) bottomTexts() {
	height := 0.0
	for _, text := range c.content.Texts {
		if text.Enabled && text.Position == "before_footer" {
			if title := expand(text.Title, c.values); title != "" {
				height += float64(len(c.wrap(title, sheetWidth, c.baseSize+1, true)))*lineHeight(c.baseSize+1) + 0.5
			}
			if body := expand(text.Text, c.values); body != "" {
				height += float64(len(c.wrap(body, sheetWidth, c.baseSize, false)))*lineHeight(c.baseSize) + bodyGap
			}
		}
	}
	if height == 0 {
		return
	}
	if c.y+height > c.bottom && height < c.bottom-pageTopFollow {
		c.newPage()
	}
	c.y = max(c.y, c.bottom-height)
	c.texts("before_footer")
}

// demand zeigt bei Mahnungen die offene Forderung als Gegenüberstellung.
func (c *canvas) demand() {
	if len(c.sheet.demand) == 0 {
		return
	}
	height := lineHeight(c.baseSize) + 1.6
	for _, entry := range c.sheet.demand {
		c.ensure(height)
		if entry.bold {
			c.line(sheetLeft, c.y, sheetLeft+110, c.y, 0.3, c.accent)
		}
		c.one(sheetLeft, c.y+0.8, 60, entry.label, "L", c.baseSize, entry.bold, black)
		c.one(sheetLeft+60, c.y+0.8, 50, entry.value, "R", c.baseSize, entry.bold, black)
		c.y += height
	}
	c.y += bodyGap
}

// totals hält die Summen zusammen auf einer Seite.
func (c *canvas) totals() {
	rows := append(slices.Clone(c.view.sums), c.sheet.totals...)
	if len(rows) == 0 {
		return
	}
	height := lineHeight(c.baseSize) + 1.2
	c.onBreak = nil
	c.ensure(float64(len(rows))*height + 4)
	const left, labelWidth, valueWidth = sheetLeft + 55, 75.0, 35.0
	for _, entry := range rows {
		c.ensure(height) // viele Abschläge füllen mehr als eine Seite
		if entry.bold {
			c.line(left, c.y+0.4, left+labelWidth+valueWidth, c.y+0.4, 0.4, c.accent)
			c.y++
		}
		c.one(left, c.y, labelWidth, entry.label, "R", c.baseSize, entry.bold, black)
		c.one(left+labelWidth, c.y, valueWidth, entry.value, "R", c.baseSize, entry.bold, black)
		c.y += height
	}
	// Etwas enger, wenn sonst nur die Zahlungsbedingungen auf eine neue Seite rutschen.
	c.y += min(5, max(2, c.bottom-c.y-lineHeight(c.baseSize)))
}

// payment setzt Zahlungsbedingungen und GiroCode nebeneinander.
func (c *canvas) payment() {
	terms := ""
	if c.sheet.fixedTerms || c.on(optPaymentTerms) {
		terms = firstNonEmpty(expand(c.content.PaymentTerms, c.values), c.sheet.terms)
	}
	terms = joinNonEmpty("\n", terms, c.sheet.discount)
	code := [][]bool(nil)
	if c.on(optGiroCode) && c.sheet.giro != "" {
		code = giroModules(c.sheet.giro)
	}
	if code == nil {
		c.paragraph(terms, false, bodyGap)
		return
	}
	c.ensure(giroSize + 7)
	top, page := c.y, c.PageNo()
	c.drawCode(code, sheetLeft+sheetWidth-giroSize, top)
	c.one(sheetLeft+sheetWidth-giroSize-4, top+giroSize+0.5, giroSize+4, c.sheet.words.say("GiroCode: mit Banking-App zahlen"), "R", 6.5, false, grey)
	c.block(sheetLeft, sheetWidth-giroSize-8, terms, c.baseSize, false, black, bodyGap)
	if c.PageNo() == page {
		c.y = max(c.y, top+giroSize+6)
	}
}

// drawCode zeichnet den Code als Flächen; das bleibt in jeder Größe scharf.
func (c *canvas) drawCode(code [][]bool, x, y float64) {
	module := giroSize / float64(len(code))
	c.SetFillColor(0, 0, 0)
	for i, row := range code {
		for start := 0; start < len(row); start++ {
			end := start
			for end < len(row) && row[end] {
				end++
			}
			if end > start {
				c.Rect(x+float64(start)*module, y+float64(i)*module, float64(end-start)*module, module, "F")
				start = end
			}
		}
	}
}

func (c *canvas) signature() {
	if !c.on(optSignature) || len(c.sheet.signature) == 0 {
		return
	}
	c.ensure(34)
	if c.sheet.signTitle != "" {
		c.paragraph(c.sheet.signTitle, true, 0)
	}
	width := (sheetWidth - 10*float64(len(c.sheet.signature)-1)) / float64(max(2, len(c.sheet.signature)))
	for i, label := range c.sheet.signature {
		x := sheetLeft + float64(i)*(width+10)
		c.line(x, c.y+16, x+width, c.y+16, 0.2, grey)
		c.one(x, c.y+16.8, width, label, "L", 7.5, false, grey)
	}
	c.y += 26
}

// ---------------------------------------------------------------------------
// Positionstabelle
// ---------------------------------------------------------------------------

type tableColumn struct {
	key, label string
	x, width   float64
	right      bool
}

// countedUnits versteht jeder ohne Angabe; andere Einheiten stehen neben der Menge.
var countedUnits = []string{"", "Stück", "Set"}

var leftAligned = []string{colPosition, colDescription, colSerial, colUnit, colDuration, colNote}

func (c *canvas) columns() []tableColumn {
	var chosen []tableColumn
	total := 0.0
	for _, entry := range c.content.Columns {
		if entry.Key == colDuration && !slices.ContainsFunc(c.view.lines, func(line sheetLine) bool { return line.duration != "" }) {
			continue
		}
		if !entry.Visible || !c.sheet.priced && slices.Contains([]string{colUnitPrice, colDiscount, colVat, colTotal}, entry.Key) {
			continue
		}
		chosen = append(chosen, tableColumn{key: entry.Key, label: expand(entry.Label, c.values), width: float64(entry.Width), right: !slices.Contains(leftAligned, entry.Key)})
		total += float64(entry.Width)
	}
	x := sheetLeft
	for i := range chosen {
		chosen[i].x, chosen[i].width = x, chosen[i].width/total*sheetWidth
		x += chosen[i].width
	}
	return chosen
}

func (column tableColumn) align() string {
	if column.right {
		return "R"
	}
	return "L"
}

const cellPadding = 1.2

func (c *canvas) tableHead(columns []tableColumn) {
	size := c.baseSize - 0.5
	height := lineHeight(size) + 2.6
	for _, column := range columns { // alle Überschriften gleich groß
		size = min(size, c.fit(c.font.clean(column.label), column.width-2*cellPadding, size, true))
	}
	color := black
	switch c.style.TableHeader {
	case "filled":
		c.box(sheetLeft, c.y, sheetWidth, height, c.accent)
		color = c.onAccent()
	case "lines":
		c.line(sheetLeft, c.y, sheetLeft+sheetWidth, c.y, 0.4, c.accent)
		c.line(sheetLeft, c.y+height, sheetLeft+sheetWidth, c.y+height, 0.4, c.accent)
	default:
		c.line(sheetLeft, c.y+height, sheetLeft+sheetWidth, c.y+height, 0.2, light)
	}
	for _, column := range columns {
		c.one(column.x+cellPadding, c.y+1.3, column.width-2*cellPadding, column.label, column.align(), size, true, color)
	}
	c.y += height + 0.8
}

// table druckt die Positionen; lange Texte brechen um und laufen auf der nächsten
// Seite unter einer wiederholten Kopfzeile weiter.
func (c *canvas) table() {
	columns := c.columns()
	size, height := c.baseSize, lineHeight(c.baseSize)
	c.ensure(3 * (height + 2))
	c.tableHead(columns)
	head := func() { c.tableHead(columns) }
	c.onBreak = head
	shows := func(key string) bool {
		return slices.ContainsFunc(columns, func(column tableColumn) bool { return column.key == key })
	}
	showDiscount, showDuration, showUnit, words := shows(colDiscount), shows(colDuration), shows(colUnit), c.sheet.words
	lines := c.view.lines
	showRate := c.sheet.priced && !shows(colVat)
	stripe := c.tint(0.08)
	for i, line := range lines {
		if line.heading != "" && (i == 0 || lines[i-1].heading != line.heading) {
			title := c.sheet.words.known(c.sheet.words.say(line.heading))
			c.onBreak = head
			c.ensure(4*height + 4)
			c.sectionHead(title)
			c.onBreak = func() { head(); c.sectionHead(title) }
		}
		cells, count := make([][]string, len(columns)), 1
		for j, column := range columns {
			switch {
			case column.key == colDescription:
				text := line.description
				if !c.on(optItemDetails) {
					text, _, _ = strings.Cut(text, "\n")
				}
				if line.duration != "" && !showDuration {
					text += "\n" + words.sayf("Dauer: %s", line.duration)
					if line.usage.DurationRate > 0 {
						text += " × " + words.money(line.usage.DurationRate)
					}
				}
				if line.discount != "" && !showDiscount {
					text += "\n" + c.sheet.words.sayf("abzgl. %s Rabatt", line.discount)
				}
				if showRate && line.rate != c.view.rate {
					text += "\n" + words.sayf("USt. %s", words.percent(line.rate))
				}
				cells[j] = c.wrap(text, column.width-2*cellPadding, size, false)
			case column.key == colPosition:
				cells[j] = []string{fmt.Sprint(i + 1)}
			case column.key == colDiscount:
				cells[j] = []string{line.discount}
			case column.key == colQuantity && c.sheet.priced && !showUnit && !slices.Contains(countedUnits, line.unit):
				cells[j] = []string{joinNonEmpty(" ", line.cells[column.key], line.cells[colUnit])}
			case column.key == colDuration:
				cells[j] = []string{line.duration}
			case column.right || column.key == colUnit:
				cells[j] = []string{line.cells[column.key]}
			default:
				cells[j] = c.wrap(line.cells[column.key], column.width-2*cellPadding, size, false)
			}
			count = max(count, len(cells[j]))
		}
		c.ensure(min(float64(count), 3) * height)
		for k := range count {
			c.ensure(height)
			if c.style.RowStripes && i%2 == 1 {
				c.box(sheetLeft, c.y-0.4, sheetWidth, height+0.4, stripe)
			}
			for j, column := range columns {
				if k < len(cells[j]) && cells[j][k] != "" {
					c.one(column.x+cellPadding, c.y, column.width-2*cellPadding, cells[j][k], column.align(), size, false, black)
				}
			}
			c.y += height
		}
		if line.usage.Contents != "" && c.on(optContents) {
			for _, column := range columns {
				if column.key == colDescription {
					c.contents(line, column.x+cellPadding, column.width-2*cellPadding)
				}
			}
		}
		if c.style.RowLines {
			c.line(sheetLeft, c.y+0.5, sheetLeft+sheetWidth, c.y+0.5, 0.15, light)
		}
		c.y += 1.6
	}
	c.onBreak = nil
	c.y += 3
}

// sectionHead beginnt einen Abschnitt; die Überschrift bleibt bei ihrer ersten Position und
// wird auf der nächsten Seite wiederholt.
func (c *canvas) sectionHead(title string) {
	size := c.baseSize + 1
	c.one(sheetLeft+cellPadding, c.y+0.8, sheetWidth-2*cellPadding, title, "L", size, true, c.accentText())
	c.y += lineHeight(size) + 1.8
}

var containedPart = regexp.MustCompile(`^(\d+) [×x] (.+)$`)

// contents listet klein, was in einem Set steckt.
func (c *canvas) contents(line sheetLine, x, width float64) {
	size := c.baseSize - 2
	height := lineHeight(size)
	rows := strings.Split(line.usage.Contents, "\n")
	if !line.single {
		rows = append([]string{c.sheet.words.sayf("Je %s:", c.sheet.words.known(line.unit))}, rows...)
	}
	for _, text := range rows {
		amount, indent := "", 0.0
		if part := containedPart.FindStringSubmatch(strings.TrimSpace(text)); part != nil {
			amount, text, indent = part[1], part[2], 7
		}
		for i, row := range c.wrap(text, width-indent, size, false) {
			c.ensure(height)
			if i == 0 && amount != "" {
				c.one(x, c.y, indent-2, amount, "R", size, false, grey)
			}
			c.row(x+indent, c.y, width-indent, row, "L", size, false, grey)
			c.y += height
		}
	}
}
