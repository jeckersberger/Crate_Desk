package doctext

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestRowsKeepColumnsTogether(t *testing.T) {
	// Zwei Blöcke nebeneinander, das Bild ist um drei Prozent geneigt.
	var tsv strings.Builder
	tsv.WriteString("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n")
	for i, row := range [][2]string{{"Netto", "100,00"}, {"Steuer", "19,00"}, {"Gesamt", "119,00"}} {
		top := 100 + 40*i
		for n, cell := range row {
			left := 50 + 900*n
			tsv.WriteString(strings.Join([]string{"5", "1", "1", "1", string(rune('1' + i)), "1", itoa(left), itoa(top + left*3/100), "120", "20", "9" + string(rune('0'+n)), cell}, "\t") + "\n")
		}
	}
	lines := rows(parseTSV(tsv.String()))
	if len(lines) != 3 {
		t.Fatalf("%d Zeilen: %+v", len(lines), lines)
	}
	for i, want := range []string{"Netto 100,00", "Steuer 19,00", "Gesamt 119,00"} {
		if got := strings.Join(strings.Fields(lines[i].Text), " "); got != want {
			t.Errorf("Zeile %d: %q", i, got)
		}
	}
	first := lines[0]
	at := strings.Index(first.Text, "100,00")
	if first.Confidence(at, at+6) != 91 || first.Confidence(0, len(first.Text)) != 90 {
		t.Errorf("Sicherheit falsch zugeordnet: %+v", first)
	}
	if rows(nil) != nil || len(parseTSV("kaputt\n5\tx\n")) != 0 {
		t.Error("leere und beschädigte Tabellen")
	}
}

func itoa(n int) string {
	var out []byte
	for ; n > 0; n /= 10 {
		out = append([]byte{byte('0' + n%10)}, out...)
	}
	return string(out)
}

// photo ist ein weißes Bild mit einer dunklen Ecke oben links.
func photo(t *testing.T, turn uint16) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for y := range 40 {
		for x := range 80 {
			shade := uint8(255)
			if x < 16 && y < 16 {
				shade = 0
			}
			picture.Set(x, y, color.RGBA{shade, shade, shade, 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, nil); err != nil {
		t.Fatal(err)
	}
	if turn == 0 {
		return out.Bytes()
	}
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	exif = binary.BigEndian.AppendUint16(exif, turn)
	exif = append(exif, 0, 0, 0, 0, 0, 0)
	head := []byte{0xff, 0xd8, 0xff, 0xe1}
	head = binary.BigEndian.AppendUint16(head, uint16(len(exif)+2))
	return append(append(head, exif...), out.Bytes()[2:]...)
}

func TestCameraTurn(t *testing.T) {
	for turn, corner := range map[uint16]image.Point{0: {4, 4}, 1: {4, 4}, 3: {75, 35}, 6: {35, 4}, 8: {4, 75}} {
		content := photo(t, turn)
		config, _, err := image.Decode(bytes.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		upright := shrink(config, orientation(content))
		if upright.GrayAt(corner.X, corner.Y).Y > 60 {
			t.Errorf("Drehung %d: dunkle Ecke nicht bei %v in %v", turn, corner, upright.Rect)
		}
	}
	for _, broken := range [][]byte{nil, {0xff, 0xd8}, {0xff, 0xd8, 0xff, 0xe1, 0xff, 0xff}, photo(t, 6)[:30], photo(t, 99)} {
		if orientation(broken) != 1 {
			t.Errorf("beschädigtes EXIF: %x", broken[:min(len(broken), 8)])
		}
	}
}

func TestPicturesThatAreRefused(t *testing.T) {
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 9000, 9000))); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{"zu viele Bildpunkte": huge.Bytes(), "kein Bild": []byte("hallo"), "abgeschnitten": photo(t, 0)[:200], "leer": nil} {
		if _, err := grayPicture(content); !errors.Is(err, ErrUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Read(context.Background(), []byte("hallo")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("Read: %v", err)
	}
}

func TestEvenLightRemovesShadow(t *testing.T) {
	picture := image.NewGray(image.Rect(0, 0, 320, 64))
	for y := range 64 {
		for x := range 320 {
			picture.SetGray(x, y, color.Gray{Y: uint8(80 + x/2)})
		}
	}
	evenLight(picture)
	if left, right := picture.GrayAt(20, 30).Y, picture.GrayAt(300, 30).Y; left < 180 || right < 180 {
		t.Errorf("Papier links %d, rechts %d", left, right)
	}
}
