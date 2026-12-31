package application

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/jung-kurt/gofpdf/v2"
)

// word ist ein im PDF gesetzter Text mit seiner Lage in Millimetern ab oben links.
type word struct {
	page                int
	x, y, width, height float64
	text                string
}

var (
	textPattern   = regexp.MustCompile(`(?s)BT ([\d.\-]+) ([\d.\-]+) Td \((.*?[^\\]|)\) ?Tj ET`)
	fontPattern   = regexp.MustCompile(`BT /F(\w+) ([\d.]+) Tf ET`)
	streamPattern = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
)

func unescape(raw string) string {
	var out strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			if raw[i] == 'r' {
				out.WriteByte('\r')
				continue
			}
		}
		out.WriteByte(raw[i])
	}
	return out.String()
}

func decodeUTF16(raw string) string {
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])<<8|uint16(raw[i+1]))
	}
	return string(utf16.Decode(units))
}

// words liest alle Texte eines erzeugten PDFs samt Lage.
func words(t *testing.T, raw []byte, font string) []word {
	t.Helper()
	chosen, err := loadFont(font)
	if err != nil {
		t.Fatal(err)
	}
	measure := gofpdf.New("P", "mm", "A4", "")
	measure.AddUTF8FontFromBytes("Beleg", "", chosen.regular)
	measure.AddUTF8FontFromBytes("Beleg", "B", chosen.bold)
	var found []word
	page := 0
	for _, match := range streamPattern.FindAllSubmatch(raw, -1) {
		reader, err := zlib.NewReader(bytes.NewReader(match[1]))
		if err != nil {
			continue
		}
		content, _ := io.ReadAll(reader) // das letzte Byte der Prüfsumme kann ein Zeilenende sein
		if !bytes.Contains(content, []byte("Tj ET")) {
			continue
		}
		page++
		size, faces := 0.0, map[string]string{}
		for _, line := range regexp.MustCompile(`(?s)BT .*? ET`).FindAllString(string(content), -1) {
			if parts := fontPattern.FindStringSubmatch(line); parts != nil {
				size, _ = strconv.ParseFloat(parts[2], 64)
				faces["now"] = parts[1]
				continue
			}
			parts := textPattern.FindStringSubmatch(line)
			if parts == nil {
				t.Fatalf("Text nicht lesbar: %q", line)
			}
			x, _ := strconv.ParseFloat(parts[1], 64)
			y, _ := strconv.ParseFloat(parts[2], 64)
			entry := word{page: page, x: x * pointToMM, height: size * pointToMM * 0.72, text: decodeUTF16(unescape(parts[3]))}
			entry.y = sheetHeight - y*pointToMM - entry.height
			measure.SetFont("Beleg", "", size)
			entry.width = measure.GetStringWidth(entry.text)
			if entry.text != "" {
				found = append(found, entry)
			}
		}
	}
	return found
}

func allText(found []word) string {
	var lines []string
	for _, entry := range found {
		lines = append(lines, entry.text)
	}
	return strings.Join(lines, "\n")
}

// overlaps nennt Texte derselben Seite, die sich überdecken.
func overlaps(found []word) []string {
	var problems []string
	for i, a := range found {
		if a.x < 0 || a.x+a.width > 211 || a.y < 0 || a.y+a.height > sheetHeight {
			problems = append(problems, "außerhalb der Seite: "+a.text)
		}
		for _, b := range found[i+1:] {
			if a.page == b.page && a.x+0.3 < b.x+b.width && b.x+0.3 < a.x+a.width && a.y+0.3 < b.y+b.height && b.y+0.3 < a.y+a.height {
				problems = append(problems, a.text+" / "+b.text)
			}
		}
	}
	return problems
}
