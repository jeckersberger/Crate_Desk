package application

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // Logos liegen als PNG oder JPEG vor
	"image/png"
	"strconv"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf/v2"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Maße in Millimetern nach DIN 5008.
const (
	sheetLeft      = 25.0
	sheetWidth     = 165.0
	sheetHeight    = 297.0
	columnWidth    = 52.0 // Breite je Kopfspalte
	columnStep     = 56.5
	infoLeft       = 125.0
	infoWidth      = 65.0
	windowHeight   = 45.0
	footerSize     = 7.0
	pageTopFollow  = 24.0
	pointToMM      = 0.3528
	sheetRenderer  = 1
	contrastNeeded = 3.0
)

type rgb struct{ r, g, b int }

var (
	black = rgb{20, 20, 20}
	grey  = rgb{95, 95, 95}
	light = rgb{205, 205, 205}
	white = rgb{255, 255, 255}
)

// canvas zeichnet einen Beleg. Alle Umbrüche laufen über ensure, damit kein Text
// in die Fußzeile gerät.
type canvas struct {
	*gofpdf.Fpdf
	sheet    *sheet
	company  domain.Issuer
	style    domain.LayoutStyle
	content  domain.LayoutContent
	font     *loadedFont
	values   map[string]string
	accent   rgb
	logo     []byte
	pages    int
	y        float64
	bottom   float64
	footer   [][]string
	spilled  []string
	view     overview
	onBreak  func()
	baseSize float64
}

func parseColor(value string) rgb {
	number, err := strconv.ParseUint(strings.TrimPrefix(value, "#"), 16, 32)
	if err != nil {
		return rgb{0, 90, 170}
	}
	return rgb{int(number >> 16 & 0xff), int(number >> 8 & 0xff), int(number & 0xff)}
}

func (c rgb) luminance() float64 {
	return (0.2126*square(c.r) + 0.7152*square(c.g) + 0.0722*square(c.b))
}

func square(part int) float64 { value := float64(part) / 255; return value * value }

// contrast ist das Kontrastverhältnis wie in den Regeln für barrierefreie Seiten.
func contrast(a, b rgb) float64 {
	high, low := a.luminance()+0.05, b.luminance()+0.05
	if high < low {
		high, low = low, high
	}
	return high / low
}

// onAccent wählt Schwarz oder Weiß für Text auf der Firmenfarbe.
func (c *canvas) onAccent() rgb {
	if contrast(c.accent, white) >= contrast(c.accent, black) {
		return white
	}
	return black
}

// accentText ist die Firmenfarbe für Schrift auf Papier; sehr helle Farben wären unlesbar.
func (c *canvas) accentText() rgb {
	if contrast(c.accent, white) < contrastNeeded {
		return black
	}
	return c.accent
}

func (c *canvas) tint(share float64) rgb {
	mix := func(part int) int { return int(255 - (255-float64(part))*share) }
	return rgb{mix(c.accent.r), mix(c.accent.g), mix(c.accent.b)}
}

func lineHeight(size float64) float64 { return size * pointToMM * 1.28 }

func (c *canvas) use(size float64, bold bool, color rgb) {
	style := ""
	if bold {
		style = "B"
	}
	c.SetFont("Beleg", style, size)
	c.SetTextColor(color.r, color.g, color.b)
}

// wrap bricht Text auf eine Breite um; leere Zeilen bleiben erhalten.
func (c *canvas) wrap(text string, width, size float64, bold bool) []string {
	c.use(size, bold, black)
	var rows []string
	for _, line := range strings.Split(c.font.clean(strings.TrimSpace(text)), "\n") {
		parts := c.SplitText(strings.TrimRight(line, " "), width)
		if len(parts) == 0 {
			parts = []string{""}
		}
		rows = append(rows, parts...)
	}
	return rows
}

// fit verkleinert die Schrift, bis eine Zeile in die Breite passt.
func (c *canvas) fit(text string, width, size float64, bold bool) float64 {
	c.use(size, bold, black)
	for size > 4 && c.GetStringWidth(text) > width {
		size -= 0.25
		c.SetFontSize(size)
	}
	return size
}

func (c *canvas) row(x, y, width float64, text, align string, size float64, bold bool, color rgb) {
	c.use(size, bold, color)
	c.SetXY(x, y)
	c.CellFormat(width, lineHeight(size), text, "", 0, align, false, 0, "")
}

// one schreibt genau eine Zeile und verkleinert sie bei Bedarf.
func (c *canvas) one(x, y, width float64, text, align string, size float64, bold bool, color rgb) {
	text = c.font.clean(strings.ReplaceAll(text, "\n", " "))
	c.row(x, y, width, text, align, c.fit(text, width, size, bold), bold, color)
}

func (c *canvas) line(x1, y1, x2, y2, width float64, color rgb) {
	c.SetDrawColor(color.r, color.g, color.b)
	c.SetLineWidth(width)
	c.Line(x1, y1, x2, y2)
}

func (c *canvas) box(x, y, width, height float64, color rgb) {
	c.SetFillColor(color.r, color.g, color.b)
	c.Rect(x, y, width, height, "F")
}

func (c *canvas) on(option string) bool { return c.content.Options[option] }

// ensure beginnt eine neue Seite, wenn height nicht mehr passt.
func (c *canvas) ensure(height float64) {
	if c.y+height <= c.bottom || c.y <= pageTopFollow {
		return
	}
	c.newPage()
	if c.onBreak != nil {
		c.onBreak()
	}
}

func (c *canvas) newPage() {
	c.AddPage()
	c.drawFooter()
	if c.PageNo() == 1 {
		return
	}
	c.one(sheetLeft, 11, 80, c.company.Name, "L", 8, false, grey)
	c.one(sheetLeft+85, 11, 80, joinNonEmpty(" ", c.sheet.title, c.sheet.number), "R", 8, false, grey)
	c.line(sheetLeft, 16, sheetLeft+sheetWidth, 16, 0.2, light)
	c.y = pageTopFollow
}

// paragraph schreibt fließenden Text über die volle Breite.
func (c *canvas) paragraph(text string, bold bool, gap float64) {
	c.block(sheetLeft, sheetWidth, text, c.baseSize, bold, black, gap)
}

func (c *canvas) block(x, width float64, text string, size float64, bold bool, color rgb, gap float64) {
	if strings.TrimSpace(text) == "" {
		return
	}
	height := lineHeight(size)
	for _, row := range c.wrap(text, width, size, bold) {
		c.ensure(height)
		c.row(x, c.y, width, row, "L", size, bold, color)
		c.y += height
	}
	c.y += gap
}

// flatLogo legt das Logo auf Weiß. PDF/A-3 bekommt so ein einfaches RGB-Bild ohne
// Transparenz, auch wenn die Vorlage durchsichtige Stellen hat.
func flatLogo(data []byte) ([]byte, image.Point, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, image.Point{}, fmt.Errorf("decode logo: %w", err)
	}
	if config.Width < 1 || config.Height < 1 || config.Width > 2_000 || config.Height > 2_000 {
		return nil, image.Point{}, fmt.Errorf("logo size %dx%d", config.Width, config.Height)
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, image.Point{}, fmt.Errorf("decode logo: %w", err)
	}
	flat := image.NewRGBA(image.Rect(0, 0, config.Width, config.Height))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), source, source.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := png.Encode(&out, flat); err != nil {
		return nil, image.Point{}, fmt.Errorf("encode logo: %w", err)
	}
	return out.Bytes(), flat.Bounds().Size(), nil
}

// renderSheet erzeugt das PDF und meldet die Seitenzahl. Weil die Gesamtzahl der Seiten auf
// jeder Seite steht, wird wiederholt, bis sie stimmt.
func renderSheet(s *sheet, company domain.Issuer, snapshot *domain.LayoutSnapshot) ([]byte, error) {
	if snapshot.Renderer != sheetRenderer {
		return nil, fmt.Errorf("unknown document renderer %d", snapshot.Renderer)
	}
	for pages, attempt := 1, 0; ; attempt++ {
		raw, actual, err := drawSheet(s, company, snapshot, pages)
		if err != nil {
			return nil, err
		}
		if actual == pages || attempt == 4 {
			return raw, nil
		}
		pages = actual
	}
}

func drawSheet(s *sheet, company domain.Issuer, snapshot *domain.LayoutSnapshot, pages int) ([]byte, int, error) {
	font, err := loadFont(snapshot.Style.Font)
	if err != nil {
		return nil, 0, err
	}
	c := &canvas{Fpdf: gofpdf.New("P", "mm", "A4", ""), sheet: s, company: company, style: snapshot.Style, content: snapshot.Content, font: font,
		accent: parseColor(snapshot.Style.AccentColor), logo: snapshot.Logo, pages: pages, baseSize: snapshot.Style.FontSize}
	c.values = s.placeholders(company, snapshot)
	c.view = survey(s, snapshot)
	created := s.created
	if created.IsZero() {
		created = time.Now()
	}
	c.SetCreationDate(created.UTC())
	c.SetModificationDate(created.UTC())
	c.SetCatalogSort(true)
	c.SetMargins(sheetLeft, 10, 20)
	c.SetCellMargin(0)
	c.SetAutoPageBreak(false, 0)
	c.AddUTF8FontFromBytes("Beleg", "", font.regular)
	c.AddUTF8FontFromBytes("Beleg", "B", font.bold)
	c.SetTitle(joinNonEmpty(" ", s.title, s.number), true)
	c.SetAuthor(company.Name, true)
	c.measureFooter(snapshot)
	c.newPage()
	c.letterhead(snapshot)
	c.body(snapshot)
	var out bytes.Buffer
	if err := c.Output(&out); err != nil {
		return nil, 0, fmt.Errorf("render document: %w", err)
	}
	return out.Bytes(), c.PageCount(), nil
}
