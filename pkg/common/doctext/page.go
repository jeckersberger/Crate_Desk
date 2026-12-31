package doctext

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Line is one row of a document. Columns are kept apart by spaces, so a value
// stands below its heading as it does on paper.
type Line struct {
	Text  string
	words []word
}

type word struct {
	start, end int // bytes in Text
	confidence float64
}

// Confidence says from 0 to 100 how sure the recognition is about Text[from:to].
// Text that was not recognised but stored in the document is always certain.
func (l Line) Confidence(from, to int) float64 {
	lowest := 100.0
	for _, w := range l.words {
		if w.start < to && w.end > from {
			lowest = min(lowest, w.confidence)
		}
	}
	return lowest
}

// Document is the readable content of a file.
type Document struct {
	Lines []Line
	// Scanned means that the text was recognised from a picture and may contain errors.
	Scanned bool
}

func textLines(text string) []Line {
	var lines []Line
	for row := range strings.Lines(strings.ReplaceAll(text, "\f", "\n")) {
		if row = strings.TrimRight(row, " \r\n\t"); strings.TrimSpace(row) != "" {
			lines = append(lines, Line{Text: row})
		}
	}
	return lines
}

// box is a recognised word with its place on the page.
type box struct {
	text                     string
	left, top, width, height float64
	confidence               float64
	line                     string
}

func (b box) middle() float64 { return b.top + b.height/2 }

// parseTSV reads the word table of tesseract.
func parseTSV(tsv string) []box {
	var boxes []box
	for row := range strings.Lines(tsv) {
		cells := strings.Split(strings.TrimRight(row, "\r\n"), "\t")
		if len(cells) != 12 || cells[0] != "5" || strings.TrimSpace(cells[11]) == "" {
			continue
		}
		b := box{text: strings.TrimSpace(cells[11]), line: strings.Join(cells[1:5], "/")}
		ok := true
		for i, target := range []*float64{&b.left, &b.top, &b.width, &b.height, &b.confidence} {
			value, err := strconv.ParseFloat(cells[6+i], 64)
			ok = ok && err == nil
			*target = value
		}
		if ok && b.height > 0 && b.width > 0 {
			boxes = append(boxes, b)
		}
	}
	return boxes
}

// slope is the tilt of the page: photos are hardly ever perfectly straight.
func slope(boxes []box) float64 {
	first, last := map[string]box{}, map[string]box{}
	for _, b := range boxes {
		if _, seen := first[b.line]; !seen {
			first[b.line] = b
		}
		last[b.line] = b
	}
	var tilts []float64
	for key, a := range first {
		if z := last[key]; z.left-a.left > 8*a.height {
			tilts = append(tilts, (z.middle()-a.middle())/(z.left-a.left))
		}
	}
	if len(tilts) < 3 {
		return 0
	}
	slices.Sort(tilts)
	return tilts[len(tilts)/2]
}

// rows puts words side by side that stand side by side on the page, even when
// the recognition took the columns of a table for separate blocks.
func rows(boxes []box) []Line {
	if len(boxes) == 0 {
		return nil
	}
	tilt := slope(boxes)
	heights, widths := make([]float64, 0, len(boxes)), make([]float64, 0, len(boxes))
	for i := range boxes {
		boxes[i].top -= tilt * boxes[i].left
		heights = append(heights, boxes[i].height)
		widths = append(widths, boxes[i].width/float64(utf8.RuneCountInString(boxes[i].text)))
	}
	slices.Sort(heights)
	slices.Sort(widths)
	height, letter := heights[len(heights)/2], max(widths[len(widths)/2], 1)
	slices.SortFunc(boxes, func(a, b box) int { return cmp.Compare(a.middle(), b.middle()) })
	var lines []Line
	for len(boxes) > 0 {
		count, center := 1, boxes[0].middle()
		for count < len(boxes) && boxes[count].middle()-center < 0.5*height {
			center = (center*float64(count) + boxes[count].middle()) / float64(count+1)
			count++
		}
		lines = append(lines, row(slices.Clone(boxes[:count]), letter))
		boxes = boxes[count:]
	}
	return lines
}

func row(boxes []box, letter float64) Line {
	slices.SortFunc(boxes, func(a, b box) int { return cmp.Compare(a.left, b.left) })
	var text strings.Builder
	line, column := Line{}, 0
	for i, b := range boxes {
		gap := int(math.Round(b.left/letter)) - column
		if i > 0 {
			before := boxes[i-1]
			space := b.left - before.left - before.width
			gap = max(gap, 1)
			if space < 1.6*letter {
				gap = 1 // ordinary space between two words
			}
		}
		gap = min(max(gap, 0), 200)
		text.WriteString(strings.Repeat(" ", gap))
		start := text.Len()
		text.WriteString(b.text)
		line.words = append(line.words, word{start, text.Len(), b.confidence})
		column += gap + utf8.RuneCountInString(b.text)
	}
	line.Text = text.String()
	return line
}
