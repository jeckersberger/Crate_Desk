package application

import (
	"regexp"
	"strings"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// cover füllt die erste Seite als Anschreiben: Adressen, Text und das Wichtigste zum Auftrag.
// Positionen und Summen beginnen auf der nächsten Seite.
func (c *canvas) cover(snapshot *domain.LayoutSnapshot) {
	w := c.sheet.words
	c.salutation()
	c.paragraph(expand(c.content.Intro, c.values), false, bodyGap)
	for _, text := range c.sheet.intro {
		c.paragraph(text, false, bodyGap)
	}
	c.job(snapshot)
	for _, text := range c.sheet.notes {
		c.paragraph(text, false, bodyGap)
	}
	c.y += 2
	c.ensure(4 * lineHeight(c.baseSize))
	c.paragraph(w.say("Mit freundlichen Grüßen"), false, 5)
	c.paragraph(firstNonEmpty(contactPerson(snapshot).Name, c.company.Name), false, 0)
	c.newPage()
}

var ownSalutation = regexp.MustCompile(`^(Sehr geehrte|Guten|Hallo|Liebe|Dear|Hello|Good) ?`)

// salutation ergänzt die Anrede, wenn der eigene Text keine hat.
func (c *canvas) salutation() {
	text := strings.TrimSpace(strings.Join(append([]string{expand(c.content.Intro, c.values)}, c.sheet.intro...), "\n"))
	if !ownSalutation.MatchString(text) {
		c.paragraph(c.sheet.words.say("Sehr geehrte Damen und Herren,"), false, bodyGap)
	}
}

// addresses stellt Liefer- und Rücklieferadresse nebeneinander.
func (c *canvas) addresses(known domain.LayoutContext) {
	if !c.on(optDeliveryAddress) || known.DeliveryAddress == "" {
		return
	}
	back := joinNonEmpty("\n", c.company.Name, c.company.Street, joinNonEmpty(" ", c.company.Zip, c.company.City))
	top, end := c.y, c.y
	for i, entry := range [][2]string{{"Lieferadresse", known.DeliveryAddress}, {"Rücklieferadresse", back}} {
		x, y := sheetLeft+float64(i)*(infoLeft-sheetLeft), top
		c.one(x, y, infoWidth, c.sheet.words.say(entry[0]), "L", c.baseSize, true, black)
		y += lineHeight(c.baseSize) + 1
		for _, row := range c.wrap(entry[1], infoWidth, c.baseSize, false) {
			c.row(x, y, infoWidth, row, "L", c.baseSize, false, black)
			y += lineHeight(c.baseSize)
		}
		end = max(end, y)
	}
	c.y = end + 8
}

// job fasst den Auftrag zusammen.
func (c *canvas) job(snapshot *domain.LayoutSnapshot) {
	w, known := c.sheet.words, snapshot.Context
	entries := [][2]string{}
	if c.on(optProject) {
		entries = append(entries, [2]string{"Projekt", joinNonEmpty(", ", firstNonEmpty(known.ProjectName, c.sheet.subject), known.ProjectNumber)})
	}
	if c.on(optRentalPeriod) {
		entries = append(entries, [2]string{"Von", c.view.from}, [2]string{"Bis", c.view.until}, [2]string{"Mietdauer", c.view.duration})
	}
	if c.on(optWeight) {
		entries = append(entries, w.load(known)...)
	}
	const left, labelWidth = sheetLeft + 12, 32.0
	drawn, height := false, lineHeight(c.baseSize)+0.8
	for _, entry := range entries {
		if entry[1] == "" {
			continue
		}
		for i, row := range c.wrap(entry[1], sheetWidth-12-labelWidth, c.baseSize, false) {
			c.ensure(height)
			if i == 0 {
				c.one(left, c.y, labelWidth-2, w.say(entry[0]), "L", c.baseSize, true, black)
			}
			c.row(left+labelWidth, c.y, sheetWidth-12-labelWidth, row, "L", c.baseSize, false, black)
			c.y += height
		}
		drawn = true
	}
	if drawn {
		c.y += bodyGap
	}
}

// load schreibt Gewicht und Volumen; fehlen Angaben bei einzelnen Geräten, steht „mindestens“ davor.
func (w wording) load(known domain.LayoutContext) [][2]string {
	entry := func(label string, thousandths int64, unit string, complete bool) [2]string {
		if thousandths <= 0 {
			return [2]string{label, ""}
		}
		text := w.quantity(domain.QuantityFromThousandths(thousandths)) + " " + unit
		if !complete {
			text = w.sayf("mindestens %s", text)
		}
		return [2]string{label, text}
	}
	return [][2]string{
		entry("Gewicht", (known.WeightGrams+50)/100*100, "kg", known.WeightComplete),
		entry("Volumen", (known.VolumeLitres+5)/10*10, "m³", known.VolumeComplete),
	}
}
