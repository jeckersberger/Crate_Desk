package application

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func pngOf(t *testing.T, width, height int, paint color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, paint)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// pngClaiming patches the size in the header without adding pixels.
func pngClaiming(t *testing.T, width, height uint32) []byte {
	t.Helper()
	data := pngOf(t, 20, 20, color.White)
	binary.BigEndian.PutUint32(data[16:], width)
	binary.BigEndian.PutUint32(data[20:], height)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

func TestNormalizeLogoRejectsUnsafeFiles(t *testing.T) {
	var animated bytes.Buffer
	if err := gif.Encode(&animated, image.NewPaletted(image.Rect(0, 0, 20, 20), color.Palette{color.White}), nil); err != nil {
		t.Fatal(err)
	}
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 20, 20)), nil); err != nil {
		t.Fatal(err)
	}
	scans := append(photo.Bytes(), bytes.Repeat([]byte{0xff, 0xda, 0, 0}, maxLogoScans)...)
	valid := pngOf(t, 20, 20, color.White)
	for name, test := range map[string]struct {
		data []byte
		want string
	}{
		"leer":                  {nil, "auswählen"},
		"svg":                   {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "PNG oder JPEG"},
		"gif":                   {animated.Bytes(), "PNG oder JPEG"},
		"html als png":          {[]byte("<html>\x89PNG\r\n\x1a\n"), "PNG oder JPEG"},
		"zu viele bytes":        {make([]byte, MaxLogoBytes+1), "2 MB"},
		"dekompressionsbombe":   {pngClaiming(t, 60000, 60000), "zu viele Bildpunkte"},
		"viele pixel":           {pngClaiming(t, 4999, 4999), "zu viele Bildpunkte"},
		"extrem breit":          {pngClaiming(t, 2_000_000_000, 1), "zu viele Bildpunkte"},
		"zu klein":              {pngOf(t, 8, 8, color.White), "zu klein"},
		"abgeschnitten":         {valid[:len(valid)-30], "beschädigt"},
		"falsche pixelmenge":    {pngClaiming(t, 200, 200), "beschädigt"},
		"jpeg nur kopf":         {[]byte{0xff, 0xd8, 0xff, 0xe0}, "beschädigt"},
		"jpeg mit vielen scans": {scans, "als PNG"},
	} {
		t.Run(name, func(t *testing.T) {
			logo, err := normalizeLogo(test.data)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, %v; want %q", logo, err, test.want)
			}
		})
	}
}

func TestNormalizeLogoReencodesAndShrinks(t *testing.T) {
	secret := []byte("<script>alert(1)</script>")
	logo, err := normalizeLogo(append(pngOf(t, 1600, 400, color.NRGBA{R: 200, A: 128}), secret...))
	if err != nil {
		t.Fatal(err)
	}
	if logo.ContentType != "image/png" || logo.Width != 800 || logo.Height != 200 || len(logo.Version) != 64 {
		t.Fatalf("got %s %dx%d %q", logo.ContentType, logo.Width, logo.Height, logo.Version)
	}
	if bytes.Contains(logo.Image, secret) {
		t.Fatal("trailing data survived")
	}
	img, err := png.Decode(bytes.NewReader(logo.Image))
	if err != nil {
		t.Fatal(err)
	}
	got := color.NRGBAModel.Convert(img.At(400, 100)).(color.NRGBA)
	if got.R < 198 || got.R > 202 || got.A != 128 {
		t.Fatalf("colour changed to %v", got)
	}

	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 30, 40)), nil); err != nil {
		t.Fatal(err)
	}
	small, err := normalizeLogo(photo.Bytes())
	if err != nil || small.ContentType != "image/jpeg" || small.Width != 30 || small.Height != 40 {
		t.Fatalf("got %+v, %v", small, err)
	}
}
