package domain

import "slices"

// Abschnitte eines Belegs in Druckreihenfolge.
const (
	SectionRental     = "rental"
	SectionConsumable = "consumable"
	SectionStaff      = "staff"
	SectionTransport  = "transport"
	SectionOther      = "other"
)

// Sections sind alle Abschnitte in Druckreihenfolge.
var Sections = []string{SectionRental, SectionConsumable, SectionStaff, SectionTransport, SectionOther}

// Usage ordnet eine Position einem Abschnitt zu und nennt ihre Dauer, etwa 3 Tage Miete oder
// 8 Stunden Personal. Der Einzelpreis gilt je Einheit für die ganze Dauer; so ergibt Menge mal
// Einzelpreis immer den Betrag, auch bei Staffelpreisen.
type Usage struct {
	Section string `json:"section"`
	// Category gliedert Mietgeräte, etwa Tontechnik oder Licht.
	Category string `json:"category"`
	// Contents ist der Inhalt eines Sets je Einheit, eine Zeile je Teil: „2 × XLR-Kabel“.
	Contents     string   `json:"contents"`
	Duration     Quantity `json:"duration"`
	DurationUnit string   `json:"duration_unit"`
	// DurationRate ist der Preis je Tag oder Stunde; 0, wenn er sich nicht glatt ergibt.
	DurationRate int64 `json:"duration_rate"`
}

// KnownSection meldet, ob der Abschnitt leer oder bekannt ist.
func (u Usage) KnownSection() bool { return u.Section == "" || slices.Contains(Sections, u.Section) }

// Timed meldet, ob die Position eine Dauer hat.
func (u Usage) Timed() bool { return u.Duration.Thousandths() > 0 }

// RateFits prüft, ob Dauer mal Preis je Zeiteinheit den Einzelpreis ergibt.
func (u Usage) RateFits(unitPrice int64) bool {
	return u.DurationRate == 0 || u.Duration.times(u.DurationRate, BasisPoints) == unitPrice
}

// PrintedSection ordnet Positionen ohne Abschnitt den weiteren Leistungen zu.
func PrintedSection(section string) string {
	if section == "" {
		return SectionOther
	}
	return section
}
