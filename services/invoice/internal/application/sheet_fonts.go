package application

import (
	"embed"
	"strings"
	"sync"
)

// Alle wählbaren Schriften sind frei lizenziert (siehe fonts/LICENSE.txt und fonts/OFL.txt)
// und werden in jedes PDF eingebettet; PDF/A und damit ZUGFeRD verlangen das.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

const fontDejaVu = "dejavu"

type sheetFont struct {
	key, label, regular, bold string
}

var sheetFonts = []sheetFont{
	{fontDejaVu, "DejaVu Sans (schmal, gut lesbar)", "DejaVuSansCondensed.ttf", "DejaVuSansCondensed-Bold.ttf"},
	{"liberation-sans", "Liberation Sans (ähnlich Arial)", "LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf"},
	{"carlito", "Carlito (ähnlich Calibri)", "Carlito-Regular.ttf", "Carlito-Bold.ttf"},
	{"liberation-serif", "Liberation Serif (ähnlich Times)", "LiberationSerif-Regular.ttf", "LiberationSerif-Bold.ttf"},
}

func fontChoices() []Choice {
	choices := make([]Choice, len(sheetFonts))
	for i, font := range sheetFonts {
		choices[i] = Choice{Key: font.key, Label: font.label}
	}
	return choices
}

type loadedFont struct {
	regular, bold []byte
	known         map[rune]bool
}

var (
	fontCache = map[string]*loadedFont{}
	fontMutex sync.Mutex
)

// loadFont liest beide Schnitte und merkt sich die in beiden vorhandenen Zeichen.
func loadFont(key string) (*loadedFont, error) {
	fontMutex.Lock()
	defer fontMutex.Unlock()
	if font := fontCache[key]; font != nil {
		return font, nil
	}
	chosen := sheetFonts[0]
	for _, font := range sheetFonts {
		if font.key == key {
			chosen = font
		}
	}
	regular, err := fontFiles.ReadFile("fonts/" + chosen.regular)
	if err != nil {
		return nil, err
	}
	bold, err := fontFiles.ReadFile("fonts/" + chosen.bold)
	if err != nil {
		return nil, err
	}
	known, other := glyphs(regular), glyphs(bold)
	for char := range known {
		if !other[char] {
			delete(known, char)
		}
	}
	fontCache[key] = &loadedFont{regular: regular, bold: bold, known: known}
	return fontCache[key], nil
}

// clean ersetzt Zeichen ohne Schriftbild und entfernt Steuerzeichen.
func (font *loadedFont) clean(text string) string {
	return strings.Map(func(char rune) rune {
		switch {
		case char == '\n':
			return char
		case char == '\r':
			return -1
		case char == '\t', char == '\u00a0', char == '\u202f':
			return ' '
		case char < ' ' || char > 0xFFFF || !font.known[char]:
			return '?'
		}
		return char
	}, text)
}
