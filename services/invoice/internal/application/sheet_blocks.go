package application

import (
	"bytes"
	"strings"

	"github.com/jung-kurt/gofpdf/v2"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// piece ist eine Zeile eines Blocks, mit oder ohne Bezeichnung.
type piece struct {
	label, value string
	bold         bool
}

// groupIBAN schreibt die IBAN in Vierergruppen.
func groupIBAN(iban string) string {
	compact, grouped := strings.ReplaceAll(iban, " ", ""), ""
	for i, char := range compact {
		if i > 0 && i%4 == 0 {
			grouped += " "
		}
		grouped += string(char)
	}
	return grouped
}

// pieces liefert den Inhalt eines Pflichtblocks; leer, wenn es dazu keine Angaben gibt.
func (c *canvas) pieces(block string, snapshot *domain.LayoutSnapshot) []piece {
	var result []piece
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, piece{label: c.sheet.words.say(label), value: value})
		}
	}
	company := c.company
	switch block {
	case domain.BlockCompany:
		if company.Name != "" {
			result = append(result, piece{value: company.Name, bold: true})
		}
		add("", company.Street)
		add("", joinNonEmpty(" ", company.Zip, company.City))
		add("", prefixed(c.sheet.words.say("Tel.")+" ", company.Phone))
		add("", company.Email)
	case domain.BlockDocument:
		for _, fact := range c.sheet.facts {
			add(fact[0], fact[1])
		}
		for _, fact := range c.contextFacts(snapshot) {
			add(fact[0], fact[1])
		}
	case domain.BlockTax:
		add("Steuernummer", company.TaxNumber)
		add("USt-IdNr.", company.VatID)
	case domain.BlockRegister:
		add("", company.TradeRegister)
		add("Geschäftsführung", company.ManagingDirector)
	case domain.BlockBank:
		if company.IBAN != "" {
			add("Kontoinhaber", firstNonEmpty(company.AccountHolder, company.Name))
			add("Bank", company.BankName)
			add("IBAN", groupIBAN(company.IBAN))
			add("BIC", company.BIC)
		}
	case domain.BlockTaxNote:
		add("", c.sheet.taxNote)
	}
	return result
}

// contextFacts sind die zuschaltbaren Angaben aus Kunde, Projekt und Ansprechpartner.
func (c *canvas) contextFacts(snapshot *domain.LayoutSnapshot) [][2]string {
	cover := c.on(optCover) // dann stehen Projekt, Zeitraum und Adresse im Anschreiben
	on := func(option string) bool { return c.on(option) }
	known := snapshot.Context
	var facts [][2]string
	if on(optCustomerNumber) {
		facts = append(facts, [2]string{"Kundennummer", known.CustomerNumber})
	}
	if on(optProject) && !cover {
		facts = append(facts, [2]string{"Projekt", joinNonEmpty(", ", known.ProjectName, known.ProjectNumber)})
	}
	if on(optRentalPeriod) && !cover {
		facts = append(facts, c.view.facts(c.sheet.words)...)
	}
	if on(optDeliveryAddress) && !cover {
		facts = append(facts, [2]string{"Lieferanschrift", known.DeliveryAddress})
	}
	if contact := contactPerson(snapshot); on(optContactPerson) && contact.Name != "" {
		facts = append(facts, [2]string{"Ansprechpartner", contact.Name}, [2]string{"Telefon", contact.Phone}, [2]string{"E-Mail", contact.Email})
	}
	return facts
}

func contactPerson(snapshot *domain.LayoutSnapshot) domain.Contact {
	chosen := snapshot.Content.Contact
	if chosen.Mode == "fixed" {
		return domain.Contact{Name: chosen.Name, Phone: chosen.Phone, Email: chosen.Email}
	}
	if snapshot.Context.Author != nil {
		return *snapshot.Context.Author
	}
	return domain.Contact{}
}

// blocksAt nennt die Blöcke eines Platzes in fester Reihenfolge.
func (c *canvas) blocksAt(slot string) []string {
	var found []string
	for _, rule := range blockRules {
		if c.style.Blocks[rule.Key] == slot {
			found = append(found, rule.Key)
		}
	}
	return found
}

func inline(entry piece) string {
	if entry.label == "" {
		return entry.value
	}
	return entry.label + ": " + entry.value
}

// stack setzt Zeilen untereinander und liefert die Höhe; mit draw=false wird nur gemessen.
func (c *canvas) stack(entries []piece, x, y, width float64, align string, size float64, paired, draw bool) float64 {
	start, height := y, lineHeight(size)
	for _, entry := range entries {
		if paired && entry.label != "" {
			labelWidth := width * 0.42
			values := c.wrap(entry.value, width-labelWidth, size, false)
			if draw {
				c.one(x, y, labelWidth-1.5, entry.label, "L", size, false, grey)
				for i, row := range values {
					c.row(x+labelWidth, y+float64(i)*height, width-labelWidth, row, "L", size, false, black)
				}
			}
			y += float64(len(values)) * height
			continue
		}
		for _, row := range c.wrap(inline(entry), width, size, entry.bold) {
			if draw {
				c.row(x, y, width, row, align, size, entry.bold, black)
			}
			y += height
		}
	}
	return y - start
}

// measureFooter baut die Fußzeile vorab, weil ihre Höhe den Platz für den Text bestimmt.
func (c *canvas) measureFooter(snapshot *domain.LayoutSnapshot) {
	var columns [][]piece
	for i, slot := range footerSlots {
		var entries []piece
		for _, block := range c.blocksAt(slot) {
			entries = append(entries, c.pieces(block, snapshot)...)
		}
		if i < len(c.style.Footer) {
			if text := expand(c.style.Footer[i], c.values); text != "" {
				entries = append(entries, piece{value: text})
			}
		}
		if len(entries) > 0 {
			columns = append(columns, entries)
		}
	}
	rows := 0
	for _, entries := range columns {
		var lines []string
		for _, entry := range entries {
			lines = append(lines, c.wrap(inline(entry), c.footerWidth(len(columns)), footerSize, false)...)
		}
		c.footer = append(c.footer, lines)
		rows = max(rows, len(lines))
	}
	c.bottom = sheetHeight - 14 - float64(rows)*lineHeight(footerSize) - 4
}

func (c *canvas) footerWidth(columns int) float64 {
	return (sheetWidth - float64(columns-1)*4) / float64(columns)
}

func (c *canvas) drawFooter() {
	top := c.bottom + 3
	if len(c.footer) > 0 {
		c.line(sheetLeft, top, sheetLeft+sheetWidth, top, 0.2, light)
	}
	width := c.footerWidth(max(1, len(c.footer)))
	for i, lines := range c.footer {
		for j, text := range lines {
			c.row(sheetLeft+float64(i)*(width+4), top+1.5+float64(j)*lineHeight(footerSize), width, text, "L", footerSize, false, grey)
		}
	}
	if c.on(optPageNumbers) {
		c.one(sheetLeft, sheetHeight-10, sheetWidth, c.sheet.words.sayf("Seite %d von %d", c.PageNo(), c.pages), "R", footerSize, false, grey)
	}
}

// letterhead zeichnet Kopf, Adressfenster und Infoblock der ersten Seite.
func (c *canvas) letterhead(snapshot *domain.LayoutSnapshot) {
	window := 45.0
	if c.style.Window == "A" {
		window = 27
	}
	rightEnd := 0.0
	for i, slot := range headerSlots {
		limit := window - 2
		if slot == domain.SlotHeaderRight {
			limit = window + 45 // rechts ist neben dem Adressfenster Platz
		}
		if end := c.headerColumn(snapshot, i, slot, limit, window); slot == domain.SlotHeaderRight {
			rightEnd = end
		}
	}
	if c.on(optFoldingMarks) {
		for _, mark := range []float64{window + 60, window + 165} {
			c.line(4, mark, 8, mark, 0.2, grey)
		}
		c.line(4, 148.5, 10, 148.5, 0.2, grey)
	}
	if c.on(optSenderLine) {
		sender := joinNonEmpty(" · ", c.company.Name, c.company.Street, joinNonEmpty(" ", c.company.Zip, c.company.City))
		c.one(sheetLeft, window+13, 80, sender, "L", 6.5, false, grey)
		c.line(sheetLeft, window+16.4, sheetLeft+80, window+16.4, 0.1, light)
	}
	addressEnd := c.recipient(window + 17.7)
	infoTop := window + 5
	if rightEnd > infoTop {
		infoTop = rightEnd + 3
	}
	infoEnd := infoTop
	for _, block := range c.blocksAt(domain.SlotInfo) {
		if entries := c.pieces(block, snapshot); len(entries) > 0 {
			infoEnd += c.stack(entries, infoLeft, infoEnd, infoWidth, "L", 8.5, true, true) + 2
		}
	}
	c.y = max(window+windowHeight+8.5, addressEnd+6, infoEnd+4, rightEnd+4)
}

// recipient schreibt die Kundenanschrift. Bis sechs Zeilen passen ins Fenster; darüber wird
// die Schrift kleiner, und was dann noch übersteht, schiebt den Text nach unten.
func (c *canvas) recipient(top float64) float64 {
	const available = windowHeight - 17.7
	size, rows := 10.5, []string(nil)
	for ; ; size -= 0.5 {
		rows = c.wrap(strings.Join(c.sheet.recipient, "\n"), 80, size, false)
		if size <= 7 || float64(len(rows))*lineHeight(size) <= available {
			break
		}
	}
	for i, text := range rows {
		c.row(sheetLeft, top+float64(i)*lineHeight(size), 80, text, "L", size, false, black)
	}
	return top + float64(len(rows))*lineHeight(size)
}

// headerColumn setzt Logo und Blöcke einer Kopfspalte. Was nicht über das Adressfenster
// passt, rückt unter die Überschrift, statt etwas zu überdecken.
func (c *canvas) headerColumn(snapshot *domain.LayoutSnapshot, index int, slot string, limit, window float64) float64 {
	x, y := sheetLeft+float64(index)*columnStep, 9.0
	align := []string{"L", "C", "R"}[index]
	if "header_"+c.style.LogoPosition == slot {
		y = c.drawLogo(index, align, y, window-3)
	}
	for _, block := range c.blocksAt(slot) {
		entries := c.pieces(block, snapshot)
		if len(entries) == 0 {
			continue
		}
		if y+c.stack(entries, x, y, columnWidth, align, 8, false, false) > limit {
			c.spilled = append(c.spilled, block)
			continue
		}
		y += c.stack(entries, x, y, columnWidth, align, 8, false, true) + 1.5
	}
	return y
}

// drawLogo zeichnet das Logo oder ersatzweise den Firmennamen und liefert das untere Ende.
func (c *canvas) drawLogo(index int, align string, y, limit float64) float64 {
	width := float64(c.style.LogoWidth)
	for _, slot := range headerSlots {
		if "header_"+c.style.LogoPosition != slot && len(c.blocksAt(slot)) > 0 {
			width = min(width, columnWidth) // Nachbarspalten sind belegt
		}
	}
	at := func(used float64) float64 {
		switch align {
		case "C":
			return sheetLeft + (sheetWidth-used)/2
		case "R":
			return sheetLeft + sheetWidth - used
		}
		return sheetLeft
	}
	if len(c.logo) > 0 {
		if flat, size, err := flatLogo(c.logo); err == nil {
			height := width * float64(size.Y) / float64(size.X)
			if height > limit-y {
				height = limit - y
				width = height * float64(size.X) / float64(size.Y)
			}
			c.RegisterImageOptionsReader("logo", gofpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(flat))
			c.ImageOptions("logo", at(width), y, width, height, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
			return y + height + 2
		}
	}
	width = max(width, columnWidth)
	name := c.wrap(c.company.Name, width, 15, true)
	if len(name) > 2 {
		c.one(at(width), y, width, c.company.Name, align, 15, true, c.accentText())
		return y + lineHeight(15) + 1
	}
	for _, row := range name {
		c.row(at(width), y, width, row, align, 15, true, c.accentText())
		y += lineHeight(15)
	}
	return y + 1
}
