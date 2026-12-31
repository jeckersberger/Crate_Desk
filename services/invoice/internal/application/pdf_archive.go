package application

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jung-kurt/gofpdf/v2"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Die eingebauten PDF-Schriften dürfen in PDF/A nicht verwendet werden. DejaVu
// (Lizenz siehe fonts/LICENSE.txt) wird deshalb eingebettet.
var (
	//go:embed fonts/DejaVuSansCondensed.ttf
	archiveRegular []byte
	//go:embed fonts/DejaVuSansCondensed-Bold.ttf
	archiveBold []byte
)

const archiveFamily = "DejaVu"

// newArchiveDocument ist newDocument mit eingebetteten Schriften für PDF/A-3.
// Die Seitenzahl muss vorab bekannt sein, weil gofpdf seinen Platzhalter mit
// eingebetteten Schriften nicht zuverlässig ersetzt.
func newArchiveDocument(company domain.Issuer, pages int) document {
	pdf := document{Fpdf: gofpdf.New("P", "mm", "A4", ""), family: archiveFamily, encode: archiveText}
	pdf.SetCatalogSort(true)
	pdf.AddUTF8FontFromBytes(archiveFamily, "", archiveRegular)
	pdf.AddUTF8FontFromBytes(archiveFamily, "B", archiveBold)
	return pdf.start(company, fmt.Sprint(max(pages, 1)))
}

// renderArchive erzeugt die ZUGFeRD-Rechnung: PDF/A-3 mit dem gespeicherten XML.
func renderArchive(data InvoicePDFData, xml []byte) ([]byte, error) {
	var raw []byte
	for data.Pages = 1; ; {
		var buffer bytes.Buffer
		pages, err := generateInvoice(&buffer, data)
		if err != nil {
			return nil, err
		}
		if raw = buffer.Bytes(); pages == data.Pages {
			break
		}
		data.Pages = pages
	}
	return embedInvoice(data, raw, xml)
}

func embedInvoice(data InvoicePDFData, raw, xml []byte) ([]byte, error) {
	inv := data.Invoice
	created := time.Time{}
	if inv.FinalizedAt != nil {
		created = *inv.FinalizedAt
	}
	return einvoice.EmbedXML(raw, xml, einvoice.PDFMeta{Title: inLanguage(inv.Language).say(invoiceTitle(inv.InvoiceType)) + " " + inv.InvoiceNumber, Author: data.Company.Name, Created: created})
}

// archiveText ersetzt Zeichen ohne Schriftbild, weil PDF/A sie nicht zulässt.
func archiveText(value string) string {
	known := archiveGlyphs()
	return strings.Map(func(char rune) rune {
		switch {
		case char == '\n':
			return char
		case char == '\r':
			return -1
		case char == '\t':
			return ' '
		case char < ' ' || char > 0xFFFF || !known[char]:
			return '?'
		}
		return char
	}, value)
}

// archiveGlyphs liest aus beiden Schnitten, welche Zeichen vorhanden sind.
var archiveGlyphs = sync.OnceValue(func() map[rune]bool {
	regular, bold := glyphs(archiveRegular), glyphs(archiveBold)
	for char := range regular {
		if !bold[char] {
			delete(regular, char)
		}
	}
	return regular
})

// glyphs wertet die Zeichentabelle (cmap, Format 4) einer TrueType-Schrift aus.
func glyphs(font []byte) map[rune]bool {
	u16 := func(at int) int { return int(binary.BigEndian.Uint16(font[at:])) }
	u32 := func(at int) int { return int(binary.BigEndian.Uint32(font[at:])) }
	result := map[rune]bool{}
	for table := 0; table < u16(4); table++ {
		entry := 12 + table*16
		if string(font[entry:entry+4]) != "cmap" {
			continue
		}
		cmap := u32(entry + 8)
		for sub := 0; sub < u16(cmap+2); sub++ {
			at := cmap + u32(cmap+4+sub*8+4)
			if u16(at) != 4 {
				continue
			}
			segments := u16(at+6) / 2
			for segment := 0; segment < segments; segment++ {
				end, start := u16(at+14+segment*2), u16(at+16+(segments+segment)*2)
				delta, position := u16(at+16+(2*segments+segment)*2), at+16+(3*segments+segment)*2
				for char := start; char <= end && char != 0xFFFF; char++ {
					glyph := char + delta
					if offset := u16(position); offset != 0 {
						if glyph = u16(position + offset + (char-start)*2); glyph != 0 {
							glyph += delta
						}
					}
					if glyph&0xFFFF != 0 {
						result[rune(char)] = true
					}
				}
			}
		}
	}
	return result
}
