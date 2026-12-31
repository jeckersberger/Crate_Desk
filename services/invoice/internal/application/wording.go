package application

import (
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Feste Texte der Belege und E-Mails an Kunden. Der deutsche Text ist der Schlüssel; eine
// weitere Sprache braucht nur eine Datei und einen Eintrag in documentLanguages.
//
//go:embed wording/*.json
var wordingFiles embed.FS

const germanCode = "de"

// numberStyle beschreibt Zahlen und Daten; ohne Eintrag gilt die deutsche Schreibweise.
type numberStyle struct {
	point  bool // 1,234.50 statt 1.234,50
	date   string
	moment string
}

var numberStyles = map[string]numberStyle{"en": {point: true, date: "2 Jan 2006", moment: "2 Jan 2006, 15:04"}}

// documentLanguages sind die wählbaren Sprachen in Anzeigereihenfolge.
var documentLanguages = []Choice{{Key: germanCode, Label: "Deutsch"}, {Key: "en", Label: "English"}}

var wordings = func() map[string]map[string]string {
	loaded := map[string]map[string]string{}
	for _, language := range documentLanguages[1:] {
		raw, err := wordingFiles.ReadFile("wording/" + language.Key + ".json")
		texts := map[string]string{}
		if err == nil {
			err = json.Unmarshal(raw, &texts)
		}
		if err != nil {
			panic(fmt.Sprintf("document wording %s: %v", language.Key, err))
		}
		loaded[language.Key] = texts
	}
	return loaded
}()

// wording schreibt feste Texte und Werte in der Sprache eines Belegs. Der Nullwert ist Deutsch.
type wording struct {
	code string
	own  map[string]string // Übersetzungen eigener Texte aus den Vorlagen
}

// say übersetzt einen festen Text.
func (w wording) say(text string) string {
	if translated, ok := wordings[w.code][text]; ok {
		return translated
	}
	return text
}

// sayf übersetzt einen festen Text mit Platzhaltern für Werte.
func (w wording) sayf(format string, values ...any) string {
	return fmt.Sprintf(w.say(format), values...)
}

// known übersetzt frei änderbare Texte nur, wenn sie wörtlich einem Vorschlag von CrateDesk
// oder einem übersetzten eigenen Text entsprechen. Alles andere bleibt, wie es geschrieben wurde.
func (w wording) known(text string) string {
	if translated := w.own[text]; translated != "" {
		return translated
	}
	return w.say(text)
}

func (w wording) number(german string) string {
	if !numberStyles[w.code].point {
		return german
	}
	return strings.NewReplacer(".", ",", ",", ".").Replace(german)
}

func (w wording) money(cents int64) string { return w.number(centsToEur(cents)) }

func (w wording) percent(basisPoints int64) string {
	percent := w.number(formatPercent(basisPoints))
	if numberStyles[w.code].point {
		percent = strings.ReplaceAll(percent, " ", "") // 19% statt 19 %
	}
	return percent
}

// quantity ist die einzige Stelle, an der Mengen für Belege formatiert werden.
func (w wording) quantity(quantity domain.Quantity) string { return w.number(quantity.German()) }

// duration schreibt die Dauer einer Position, etwa „3 Tage“ oder „1 Tag“; ohne Dauer leer.
func (w wording) duration(usage domain.Usage) string {
	if !usage.Timed() {
		return ""
	}
	unit := usage.DurationUnit
	if one, ok := singularUnits[unit]; ok && usage.Duration == domain.Whole(1) {
		unit = one
	}
	return w.quantity(usage.Duration) + " " + w.known(unit)
}

var singularUnits = map[string]string{"Tage": "Tag", "Stunden": "Stunde", "Wochen": "Woche", "Monate": "Monat"}

// withDuration hängt die Dauer an die Beschreibung, wo es keine eigene Spalte dafür gibt.
func (w wording) withDuration(description string, usage domain.Usage) string {
	if !usage.Timed() {
		return description
	}
	return description + "\n" + w.sayf("Dauer: %s", w.duration(usage))
}

func (w wording) date(value string) string {
	if layout := numberStyles[w.code].date; layout != "" {
		for _, known := range []string{isoDate, time.RFC3339} {
			if t, err := time.Parse(known, value); err == nil {
				return t.Format(layout)
			}
		}
	}
	return formatDate(value)
}

// moment zeigt Mietbeginn und Mietende mit Uhrzeit, wo eine eingetragen ist.
func (w wording) moment(value string) string {
	t, err := time.Parse("2006-01-02T15:04", value)
	if err != nil {
		return w.date(value)
	}
	if layout := numberStyles[w.code].moment; layout != "" {
		return t.Format(layout)
	}
	return t.Format("02.01.2006, 15:04 Uhr")
}

// layout übersetzt Überschriften und Texte einer Vorlage, ohne die Vorlage selbst zu ändern.
func (w wording) layout(style domain.LayoutStyle, content domain.LayoutContent) (domain.LayoutStyle, domain.LayoutContent) {
	if w.code == "" || w.code == germanCode {
		return style, content
	}
	style.Footer, content.Columns, content.Texts = slices.Clone(style.Footer), slices.Clone(content.Columns), slices.Clone(content.Texts)
	for _, text := range layoutTexts(&style, &content) {
		*text.value = w.known(*text.value)
	}
	return style, content
}

// layoutText ist ein änderbarer Text einer Vorlage mit seiner erlaubten Länge.
type layoutText struct {
	value *string
	limit int
}

func layoutTexts(style *domain.LayoutStyle, content *domain.LayoutContent) []layoutText {
	texts := []layoutText{{&content.Intro, maxLayoutText}, {&content.Closing, maxLayoutText}, {&content.PaymentTerms, maxLayoutText}}
	for i := range content.Texts {
		texts = append(texts, layoutText{&content.Texts[i].Title, maxLayoutTitle}, layoutText{&content.Texts[i].Text, maxLayoutText})
	}
	for i := range content.Columns {
		texts = append(texts, layoutText{&content.Columns[i].Label, maxColumnLabel})
	}
	for i := range style.Footer {
		texts = append(texts, layoutText{&style.Footer[i], maxFooterText})
	}
	return texts
}

// validateTranslations prüft die Übersetzungen eigener Texte und entfernt solche, deren
// deutscher Text in keiner Vorlage mehr steht.
func validateTranslations(settings *domain.LayoutSettings) error {
	limits := map[string]int{}
	for kind := range settings.Documents {
		style, content := resolveLayout(*settings, kind)
		for _, text := range append(layoutTexts(&style, &content), layoutTexts(&settings.Style, &content)...) {
			if known, ok := limits[*text.value]; !ok || text.limit < known {
				limits[*text.value] = text.limit
			}
		}
	}
	for code, texts := range settings.Translations {
		if code == germanCode || !validLanguage(code) {
			return badRequest("%s", unknownLanguage)
		}
		kept := map[string]string{}
		for source, translated := range texts {
			// Wie die deutschen Texte selbst: ohne Leerraum am Rand.
			source, translated = strings.TrimSpace(strings.ReplaceAll(source, "\r", "")), strings.TrimSpace(strings.ReplaceAll(translated, "\r", ""))
			limit, used := limits[source]
			if !used || translated == "" {
				continue
			}
			if err := validateTemplate("Übersetzung", translated, limit); err != nil {
				return err
			}
			if limit < maxFooterText && strings.Contains(translated, "\n") || limit == maxFooterText && strings.Count(translated, "\n") >= maxFooterLines {
				return badRequest("Die Übersetzung von „%s“ hat zu viele Zeilen.", source)
			}
			kept[source] = translated
		}
		settings.Translations[code] = kept
	}
	return nil
}

const unknownLanguage = "Diese Sprache gibt es für Belege nicht."

func validLanguage(code string) bool { return hasChoice(documentLanguages, code) }

// documentLanguage prüft die Angabe einer Anfrage; leer bedeutet Deutsch.
func documentLanguage(code *string) error {
	if *code == "" {
		*code = germanCode
	}
	if !validLanguage(*code) {
		return badRequest("%s", unknownLanguage)
	}
	return nil
}

// dunningSubject ist die Betreffzeile eines Mahnschreibens per E-Mail.
func (w wording) dunningSubject(level, number, company string) string {
	return fmt.Sprintf("%s %s - %s", w.sayf("%s zu Rechnung", w.say(dunningTitle(level))), number, company)
}

func inLanguage(code string) wording { return wording{code: code} }

// wordingView sind die festen Übersetzungen für den Editor.
func wordingView() map[string]map[string]string { return maps.Clone(wordings) }
