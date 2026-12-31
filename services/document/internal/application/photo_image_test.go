package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// quarters paints red, green, blue and grey corners (top left, top right,
// bottom left, bottom right).
func quarters(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{200, 20, 20, 255}
			switch {
			case x >= w/2 && y < h/2:
				c = color.RGBA{20, 200, 20, 255}
			case x < w/2 && y >= h/2:
				c = color.RGBA{20, 20, 200, 255}
			case x >= w/2:
				c = color.RGBA{128, 128, 128, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func jpegOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// exifTIFF carries the orientation and a readable GPS marker.
func exifTIFF(orientation uint16) []byte {
	tiff := []byte("II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00")
	tiff = binary.LittleEndian.AppendUint16(tiff, orientation)
	return append(tiff, "\x00\x00\x00\x00\x00\x00GPS-GEHEIM-49.37N"...)
}

func withEXIF(photo []byte, orientation uint16) []byte {
	body := append([]byte("Exif\x00\x00"), exifTIFF(orientation)...)
	segment := binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(body)+2))
	return bytes.Join([][]byte{photo[:2], segment, body, photo[2:]}, nil)
}

func decoded(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// corner names the dominant colour near a corner.
func corner(img image.Image, right, bottom bool) string {
	b := img.Bounds()
	x, y := b.Dx()/4, b.Dy()/4
	if right {
		x = b.Dx() * 3 / 4
	}
	if bottom {
		y = b.Dy() * 3 / 4
	}
	r, g, bl, _ := img.At(x, y).RGBA()
	switch {
	case r > g+0x4000 && r > bl+0x4000:
		return "R"
	case g > r+0x4000 && g > bl+0x4000:
		return "G"
	case bl > r+0x4000 && bl > g+0x4000:
		return "B"
	}
	return "-"
}

func layout(img image.Image) string {
	return corner(img, false, false) + corner(img, true, false) + corner(img, false, true) + corner(img, true, true)
}

func TestPhotoIsScaledUprightAndWithoutMetadata(t *testing.T) {
	photo := jpegOf(t, quarters(2400, 1200))
	// How the four corners look after the camera orientation was applied.
	for orientation, want := range map[uint16]string{0: "RGB-", 1: "RGB-", 2: "GR-B", 3: "-BGR", 4: "B-RG", 5: "RBG-", 6: "BR-G", 7: "-GBR", 8: "G-RB", 9: "RGB-"} {
		images, err := preparePhoto(context.Background(), withEXIF(photo, orientation))
		if err != nil {
			t.Fatal(err)
		}
		width, height := 1600, 800
		if orientation >= 5 && orientation <= 8 {
			width, height = 800, 1600
		}
		if images.Width != width || images.Height != height {
			t.Fatalf("orientation %d: %d x %d", orientation, images.Width, images.Height)
		}
		for name, version := range map[string][]byte{"large": images.Large, "thumbnail": images.Thumbnail} {
			img := decoded(t, version)
			if got := layout(img); got != want {
				t.Errorf("orientation %d %s: corners %s, want %s", orientation, name, got, want)
			}
			if bytes.Contains(version, []byte("Exif")) || bytes.Contains(version, []byte("GPS")) {
				t.Errorf("orientation %d %s still carries metadata", orientation, name)
			}
			if name == "large" && (img.Bounds().Dx() != width || img.Bounds().Dy() != height) {
				t.Errorf("large version has %v", img.Bounds())
			}
			if name == "thumbnail" && max(img.Bounds().Dx(), img.Bounds().Dy()) != 320 {
				t.Errorf("thumbnail has %v", img.Bounds())
			}
		}
	}
}

func TestSmallPhotosAreNotEnlargedAndTransparencyBecomesWhite(t *testing.T) {
	clear := image.NewNRGBA(image.Rect(0, 0, 60, 40))
	images, err := preparePhoto(context.Background(), pngOf(t, clear))
	if err != nil {
		t.Fatal(err)
	}
	if images.Width != 60 || images.Height != 40 {
		t.Fatalf("enlarged to %d x %d", images.Width, images.Height)
	}
	if r, g, b, _ := decoded(t, images.Thumbnail).At(30, 20).RGBA(); r < 0xf000 || g < 0xf000 || b < 0xf000 {
		t.Fatalf("transparent area is %x %x %x", r, g, b)
	}
}

// Averaging keeps the mean brightness of fine patterns; picking single pixels
// would turn them black or white.
func TestShrinkAveragesFinePatterns(t *testing.T) {
	stripes := image.NewGray(image.Rect(0, 0, 1000, 700))
	for i := range stripes.Pix {
		stripes.Pix[i] = uint8((i%1000 + i/1000) % 2 * 255)
	}
	small := shrinkPhoto(stripes, 333)
	if small.Bounds() != image.Rect(0, 0, 333, 233) {
		t.Fatalf("size %v", small.Bounds())
	}
	for i, value := range small.Pix {
		if i%4 == 3 && value != 255 || i%4 != 3 && (value < 100 || value > 155) {
			t.Fatalf("pixel %d is %d", i/4, value)
		}
	}
}

// uprightWebP is a lossy 64 x 32 picture of quarters with EXIF orientation 6.
const uprightWebP = "UklGRqYAAABXRUJQVlA4WAoAAAAIAAAAPwAAHwAAVlA4IGYAAACwBQCdASpAACAAPqlEm0mmJCKhM/zKqMAVCWQAxRGN/gH4ga650T8XeUD3vO/QSqnqEBkvYwAA/u4I2KaORz1dL9mG434ZTVIPSyc4z7n4FgNtEh9xt5E7DQ15eCbWM4qL90AAAABFWElGGgAAAE1NACoAAAAIAAEBEgADAAAAAQAGAAAAAAAA"

func TestWebPIsAccepted(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(uprightWebP)
	if err != nil {
		t.Fatal(err)
	}
	images, err := preparePhoto(context.Background(), data)
	if err != nil || images.Width != 32 || images.Height != 64 {
		t.Fatalf("%d x %d %v", images.Width, images.Height, err)
	}
	if got := layout(decoded(t, images.Large)); got != "BR-G" {
		t.Fatalf("corners %s", got)
	}
}

// webPPixel is a 1 x 1 lossless WebP file.
const webPPixel = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

func TestPhotoRejections(t *testing.T) {
	pixel, err := base64.StdEncoding.DecodeString(webPPixel)
	if err != nil {
		t.Fatal(err)
	}
	photo := jpegOf(t, quarters(200, 100))
	progressive := bytes.Clone(photo)
	progressive[bytes.Index(progressive, []byte{0xff, 0xc0})+1] = 0xc2
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"empty":             {nil, domain.ErrPhotoEmpty},
		"svg":               {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), domain.ErrPhotoType},
		"gif":               {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), domain.ErrPhotoType},
		"pdf":               {[]byte("%PDF-1.7"), domain.ErrPhotoType},
		"heic":              {[]byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"), domain.ErrPhotoType},
		"html as jpeg":      {[]byte("\xff\xd8\xff<html>"), domain.ErrPhotoDamaged},
		"cut off":           {photo[:len(photo)/4], domain.ErrPhotoDamaged},
		"webp too small":    {pixel, domain.ErrPhotoTooSmall},
		"tiny":              {pngOf(t, image.NewGray(image.Rect(0, 0, 31, 200))), domain.ErrPhotoTooSmall},
		"too wide":          {pngSize(t, 20_000, 40), domain.ErrPhotoPixels},
		"decompression":     {pngSize(t, 5000, 5000), domain.ErrPhotoPixels},
		"huge camera":       {jpegSize(photo, 9000, 6000), domain.ErrPhotoPixels},
		"large progressive": {jpegSize(progressive, 5000, 4000), domain.ErrPhotoPixels},
		"scan bomb":         {append(bytes.Clone(photo), bytes.Repeat([]byte{0xff, 0xda}, 65)...), domain.ErrPhotoDamaged},
		"too many bytes":    {append(bytes.Clone(photo), make([]byte, domain.MaxPhotoSize)...), domain.ErrPhotoTooLarge},
	} {
		if _, err := preparePhoto(context.Background(), tc.data); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

// pngSize claims other dimensions in the header without having the pixels.
func pngSize(t *testing.T, w, h uint32) []byte {
	data := pngOf(t, image.NewGray(image.Rect(0, 0, 40, 40)))
	binary.BigEndian.PutUint32(data[16:], w)
	binary.BigEndian.PutUint32(data[20:], h)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

func jpegSize(photo []byte, w, h uint16) []byte {
	data := bytes.Clone(photo)
	frame := bytes.Index(data, []byte{0xff, 0xc0})
	if frame < 0 {
		frame = bytes.Index(data, []byte{0xff, 0xc2})
	}
	binary.BigEndian.PutUint16(data[frame+5:], h)
	binary.BigEndian.PutUint16(data[frame+7:], w)
	return data
}

func TestOrientationReaderSurvivesBrokenHeaders(t *testing.T) {
	valid := withEXIF(jpegOf(t, quarters(64, 64)), 6)
	for end := range len(valid) {
		readJPEGHeader(valid[:end])
	}
	if orientation, baseline := readJPEGHeader(valid); orientation != 6 || !baseline {
		t.Fatalf("got %d %v", orientation, baseline)
	}
	chunk := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00abcdefghijEXIF"), binary.LittleEndian.AppendUint32(nil, uint32(len(exifTIFF(8))))...)
	chunk = append(chunk, exifTIFF(8)...)
	if got := readWebPOrientation(chunk); got != 8 {
		t.Fatalf("webp orientation %d", got)
	}
	for end := 12; end < len(chunk); end++ {
		readWebPOrientation(chunk[:end])
	}
	if got := tiffOrientation([]byte("MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x03\x00\x00")); got != 3 {
		t.Fatalf("big endian orientation %d", got)
	}
	tiffOrientation([]byte("II*\x00\xff\xff\xff\xff\x01\x00"))
}

func TestWaitingForTheDecoderEndsWithTheRequest(t *testing.T) {
	photoDecoding <- struct{}{}
	defer func() { <-photoDecoding }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := preparePhoto(ctx, jpegOf(t, quarters(64, 64))); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
