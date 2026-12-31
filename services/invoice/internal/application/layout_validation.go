package application

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

var (
	colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	// placeholderPattern findet Platzhalter wie {{iban}}.
	placeholderPattern = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
)

func hasChoice(choices []Choice, key string) bool {
	return slices.ContainsFunc(choices, func(choice Choice) bool { return choice.Key == key })
}

// validateSettings prüft alle Vorlagen. Pflichtangaben können hier nicht verloren gehen,
// auch wenn die Anfrage nicht aus der Oberfläche stammt.
func validateSettings(settings *domain.LayoutSettings) error {
	if err := validateStyle("Alle Belege", &settings.Style); err != nil {
		return err
	}
	for kind := range settings.Documents {
		if !slices.Contains(domain.LayoutTypes, kind) {
			return badRequest("Die Belegart ist unbekannt.")
		}
	}
	for _, kind := range domain.LayoutTypes {
		document, ok := settings.Documents[kind]
		if !ok {
			return badRequest("%s: Die Vorlage fehlt.", layoutLabels[kind])
		}
		if document.Style != nil {
			if err := validateStyle(layoutLabels[kind], document.Style); err != nil {
				return err
			}
		}
		if err := validateContent(kind, &document.Content); err != nil {
			return err
		}
		settings.Documents[kind] = document
	}
	return validateTranslations(settings)
}

func validateStyle(label string, style *domain.LayoutStyle) error {
	switch {
	case !slices.Contains([]string{"left", "center", "right", "none"}, style.LogoPosition):
		return badRequest("%s: Die Position des Logos ist unbekannt.", label)
	case style.LogoWidth < 15 || style.LogoWidth > 90:
		return badRequest("%s: Das Logo muss zwischen 15 und 90 mm breit sein.", label)
	case !colorPattern.MatchString(style.AccentColor):
		return badRequest("%s: Die Farbe ist ungültig.", label)
	case !hasChoice(fontChoices(), style.Font):
		return badRequest("%s: Die Schrift ist unbekannt.", label)
	case !(style.FontSize >= 8 && style.FontSize <= 12):
		return badRequest("%s: Die Schriftgröße muss zwischen 8 und 12 liegen.", label)
	case style.Window != "A" && style.Window != "B":
		return badRequest("%s: Die Lage des Adressfensters ist unbekannt.", label)
	case !slices.Contains([]string{"filled", "lines", "plain"}, style.TableHeader):
		return badRequest("%s: Die Darstellung der Tabelle ist unbekannt.", label)
	case len(style.Footer) > maxFooterCount:
		return badRequest("%s: Die Fußzeile hat höchstens %d Spalten.", label, maxFooterCount)
	}
	for block := range style.Blocks {
		if !slices.ContainsFunc(blockRules, func(rule BlockRule) bool { return rule.Key == block }) {
			return badRequest("%s: Ein Pflichtblock ist unbekannt.", label)
		}
	}
	for _, rule := range blockRules {
		slot := style.Blocks[rule.Key]
		if slot == "" {
			return badRequest("%s: „%s“ kann verschoben, aber nicht entfernt werden. %s", label, rule.Label, rule.Reason)
		}
		if !slices.Contains(rule.Slots, slot) {
			return badRequest("%s: „%s“ kann an diesem Platz nicht stehen.", label, rule.Label)
		}
	}
	for i := range style.Footer {
		style.Footer[i] = strings.TrimSpace(strings.ReplaceAll(style.Footer[i], "\r", ""))
		if err := validateTemplate(label+", Fußzeile", style.Footer[i], maxFooterText); err != nil {
			return err
		}
		if strings.Count(style.Footer[i], "\n") >= maxFooterLines {
			return badRequest("%s: Eine Spalte der Fußzeile hat höchstens %d Zeilen.", label, maxFooterLines)
		}
	}
	if style.Footer == nil {
		style.Footer = []string{}
	}
	return nil
}

func validateContent(kind string, content *domain.LayoutContent) error {
	label := layoutLabels[kind]
	if err := validateColumns(kind, content.Columns); err != nil {
		return err
	}
	keys := optionKeys(kind)
	for key := range content.Options {
		if !slices.Contains(keys, key) {
			return badRequest("%s: Eine Angabe ist für diese Belegart nicht vorgesehen.", label)
		}
	}
	if content.Options == nil {
		content.Options = map[string]bool{}
	}
	for _, text := range []*string{&content.Intro, &content.Closing, &content.PaymentTerms} {
		*text = strings.TrimSpace(strings.ReplaceAll(*text, "\r", ""))
		if err := validateTemplate(label, *text, maxLayoutText); err != nil {
			return err
		}
	}
	if len(content.Texts) > maxLayoutTexts {
		return badRequest("%s: Es sind höchstens %d eigene Textblöcke möglich.", label, maxLayoutTexts)
	}
	if content.Texts == nil {
		content.Texts = []domain.LayoutText{}
	}
	for i := range content.Texts {
		text := &content.Texts[i]
		text.Title, text.Text = strings.TrimSpace(text.Title), strings.TrimSpace(strings.ReplaceAll(text.Text, "\r", ""))
		if text.Title == "" && text.Text == "" {
			return badRequest("%s: Textblock %d ist leer. Bitte ausfüllen oder löschen.", label, i+1)
		}
		if strings.Contains(text.Title, "\n") {
			return badRequest("%s: Eine Überschrift darf nur eine Zeile haben.", label)
		}
		if err := validateTemplate(label+", Überschrift", text.Title, maxLayoutTitle); err != nil {
			return err
		}
		if err := validateTemplate(label+", Textblock", text.Text, maxLayoutText); err != nil {
			return err
		}
		if !hasChoice(textPositions, text.Position) {
			return badRequest("%s: Die Position von Textblock %d ist unbekannt.", label, i+1)
		}
	}
	return validateContact(label, &content.Contact)
}

func validateContact(label string, contact *domain.LayoutContact) error {
	if contact.Mode != "author" && contact.Mode != "fixed" {
		return badRequest("%s: Die Auswahl des Ansprechpartners ist unbekannt.", label)
	}
	for _, value := range []*string{&contact.Name, &contact.Phone, &contact.Email} {
		*value = strings.TrimSpace(*value)
		if err := validateTemplate(label+", Ansprechpartner", *value, maxLayoutTitle); err != nil {
			return err
		}
		if strings.Contains(*value, "\n") {
			return badRequest("%s: Die Angaben zum Ansprechpartner dürfen nur eine Zeile haben.", label)
		}
	}
	if contact.Mode == "fixed" && contact.Name == "" {
		return badRequest("%s: Bitte den Namen des festen Ansprechpartners eintragen.", label)
	}
	return validateEmail(contact.Email)
}

func validateColumns(kind string, columns []domain.LayoutColumn) error {
	label, seen := layoutLabels[kind], map[string]bool{}
	allowed := defaultColumns(kind)
	for i := range columns {
		entry := &columns[i]
		if !slices.ContainsFunc(allowed, func(known domain.LayoutColumn) bool { return known.Key == entry.Key }) || seen[entry.Key] {
			return badRequest("%s: Eine Spalte ist unbekannt oder doppelt.", label)
		}
		seen[entry.Key] = true
		entry.Label = strings.TrimSpace(entry.Label)
		if entry.Label == "" || strings.Contains(entry.Label, "\n") {
			return badRequest("%s: Jede Spalte braucht eine einzeilige Beschriftung.", label)
		}
		if err := validateTemplate(label+", Spalte", entry.Label, maxColumnLabel); err != nil {
			return err
		}
		if entry.Width < 5 || entry.Width > 80 {
			return badRequest("%s: Die Spaltenbreite muss zwischen 5 und 80 liegen.", label)
		}
		if reason := requiredColumn(kind, entry.Key); reason != "" && !entry.Visible {
			return badRequest("%s: Die Spalte „%s“ kann nicht ausgeblendet werden. %s", label, columnLabels[entry.Key], reason)
		}
	}
	for _, known := range allowed {
		if reason := requiredColumn(kind, known.Key); reason != "" && !seen[known.Key] {
			return badRequest("%s: Die Spalte „%s“ fehlt. %s", label, columnLabels[known.Key], reason)
		}
	}
	return nil
}

// validateTemplate begrenzt freie Texte und lässt nur bekannte Platzhalter zu.
func validateTemplate(label, text string, limit int) error {
	if err := validateLength(label+": Der Text", text, limit); err != nil {
		return err
	}
	for _, char := range text {
		if char != '\n' && char != '\t' && unicode.IsControl(char) {
			return badRequest("%s: Der Text enthält ungültige Zeichen.", label)
		}
	}
	for _, match := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		if !hasChoice(placeholderLabels, match[1]) {
			return badRequest("%s: Der Platzhalter „%s“ ist unbekannt.", label, match[0])
		}
	}
	return nil
}

// expand ersetzt Platzhalter in einem einzigen Durchlauf. Eingesetzte Werte werden
// nicht erneut ausgewertet; ein Kunde namens "{{iban}}" bleibt also genau so stehen.
// Zeilen, deren Platzhalter alle leer sind, entfallen.
func expand(text string, values map[string]string) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		found, filled := false, false
		line = placeholderPattern.ReplaceAllStringFunc(line, func(match string) string {
			value := values[match[2:len(match)-2]]
			found, filled = true, filled || value != ""
			return value
		})
		if !found || filled {
			kept = append(kept, line)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}
