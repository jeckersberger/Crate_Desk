package application

import (
	"slices"
	"time"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// documentHead sind die Kopfangaben eines Belegs ohne Rechnungscharakter.
type documentHead struct {
	Number, Date, Customer, Address string
	Created                         time.Time
	words                           wording
}

func (h documentHead) sheet(title string) *sheet {
	w := h.words
	return &sheet{words: w, title: w.say(title), number: h.Number, recipient: addressLines(h.Customer, h.Address), created: h.Created,
		facts: [][2]string{{"Belegnummer", h.Number}, {"Datum", w.date(h.Date)}},
		extra: map[string]string{"belegnummer": h.Number, "datum": w.date(h.Date), "kunde": h.Customer}}
}

// confirmationSheet bestätigt ein angenommenes Angebot mit unveränderten Positionen und Preisen.
func confirmationSheet(head documentHead, q *domain.Quote, items []*domain.QuoteItem) *sheet {
	w := inLanguage(q.Language)
	head.Customer, head.Address, head.words = q.CustomerName, q.CustomerAddress, w
	s := head.sheet("Auftragsbestätigung")
	s.priced, s.subject = true, q.Subject
	s.facts = append(s.facts, [2]string{"Zu Angebot", q.QuoteNumber}, [2]string{"Angebot vom", w.date(q.QuoteDate)})
	s.quoteItems(q, items)
	s.terms, s.discount = quoteTerms(w, q), joinNonEmpty("\n", quoteDiscountTerms(w, q), depositTerms(w, q))
	s.signature = []string{w.say("Ort, Datum, Unterschrift des Kunden")}
	s.extra["angebotsnummer"], s.extra["betrag"] = q.QuoteNumber, w.money(q.TotalGross)
	return s
}

// deviceSheet listet Geräte ohne Preise: Lieferschein, Rückgabeschein oder die Bestätigung
// eines Projekts, zu dem es kein Angebot gibt.
func deviceSheet(kind string, head documentHead, devices []Device) *sheet {
	w := head.words
	s := head.sheet(layoutLabels[kind])
	switch kind {
	case domain.LayoutDeliveryNote:
		s.signature = []string{"Übergeben: Ort, Datum, Unterschrift", "Erhalten: Ort, Datum, Unterschrift des Kunden"}
	case domain.LayoutReturnNote:
		s.signature = []string{"Zurückgegeben: Datum, Unterschrift des Kunden", "Angenommen: Datum, Unterschrift"}
	default:
		s.signature = []string{"Ort, Datum, Unterschrift des Kunden"}
	}
	for i := range s.signature {
		s.signature[i] = w.say(s.signature[i])
	}
	quantity := deliveredQuantity(devices)
	for _, device := range devices {
		amount := quantity(device)
		if kind == domain.LayoutReturnNote {
			amount = device.Issued
		}
		if amount == 0 {
			continue
		}
		line := sheetLine{description: device.Name, cells: map[string]string{colSerial: device.Serial, colQuantity: w.quantity(domain.Whole(amount)), colUnit: w.say("Stück"), colNote: device.Note}}
		if kind == domain.LayoutReturnNote {
			line.cells[colReturned], line.cells[colDamaged], line.cells[colOpen] = w.quantity(domain.Whole(device.Intact)), w.quantity(domain.Whole(device.Damaged)), w.quantity(domain.Whole(device.Open))
		}
		if kind == domain.LayoutOrderConfirmation && device.Serial != "" {
			line.description += "\n" + w.sayf("Seriennummer %s", device.Serial)
		}
		s.lines = append(s.lines, line)
	}
	return s
}

// deliveredQuantity entscheidet für den ganzen Beleg einheitlich: Ist schon etwas ausgegeben,
// zählt nur das; sonst das Gepackte, sonst das Geplante.
func deliveredQuantity(devices []Device) func(Device) int64 {
	issued := func(device Device) int64 { return device.Issued }
	packed := func(device Device) int64 { return device.Packed }
	for _, read := range []func(Device) int64{issued, packed} {
		if slices.ContainsFunc(devices, func(device Device) bool { return read(device) > 0 }) {
			return read
		}
	}
	return func(device Device) int64 { return device.Planned }
}
