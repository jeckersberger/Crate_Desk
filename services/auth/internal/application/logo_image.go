package application

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

const (
	// MaxLogoBytes limits the uploaded file.
	MaxLogoBytes = 2 << 20
	// maxLogoSide and maxLogoPixels are checked before any pixel is decoded, so
	// a small file cannot unpack into gigabytes.
	maxLogoSide   = 5000
	maxLogoPixels = 12_000_000
	minLogoSide   = 16
	// maxLogoScans stops JPEG files that repeat tiny progressive scans to burn CPU.
	maxLogoScans = 64
	// storedLogoSide is enough for 6 cm in print quality.
	storedLogoSide = 800
)

func logoError(message string) error {
	return apperrors.New("INVALID_LOGO", message, http.StatusBadRequest)
}

// decoding admits one image at a time, which bounds the memory of the service.
var decoding = make(chan struct{}, 1)

// normalizeLogo accepts PNG and JPEG only and returns a freshly encoded image.
// Metadata, trailing data and everything else in the upload is dropped.
func normalizeLogo(data []byte) (*domain.TenantLogo, error) {
	if len(data) == 0 {
		return nil, logoError("Bitte eine Bilddatei auswählen.")
	}
	if len(data) > MaxLogoBytes {
		return nil, logoError("Das Logo ist zu groß. Erlaubt sind höchstens 2 MB.")
	}
	contentType, decode, config := "", png.Decode, png.DecodeConfig
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		contentType = "image/png"
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		contentType, decode, config = "image/jpeg", jpeg.Decode, jpeg.DecodeConfig
		if bytes.Count(data, []byte{0xff, 0xda}) > maxLogoScans {
			return nil, logoError("Dieses Bild kann nicht verwendet werden. Bitte als PNG speichern und erneut hochladen.")
		}
	default:
		return nil, logoError("Bitte ein Bild im Format PNG oder JPEG hochladen.")
	}
	size, err := config(bytes.NewReader(data))
	if err != nil {
		return nil, logoError("Das Bild ist beschädigt und kann nicht gelesen werden.")
	}
	if size.Width > maxLogoSide || size.Height > maxLogoSide || size.Width*size.Height > maxLogoPixels {
		return nil, logoError("Das Bild hat zu viele Bildpunkte. Bitte auf höchstens 4000 x 3000 verkleinern.")
	}
	if size.Width < minLogoSide || size.Height < minLogoSide {
		return nil, logoError("Das Bild ist zu klein. Es muss mindestens 16 x 16 Bildpunkte haben.")
	}
	decoding <- struct{}{}
	defer func() { <-decoding }()
	source, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, logoError("Das Bild ist beschädigt und kann nicht gelesen werden.")
	}
	scaled := shrink(source, storedLogoSide)
	var out bytes.Buffer
	if contentType == "image/png" {
		err = png.Encode(&out, scaled)
	} else {
		err = jpeg.Encode(&out, scaled, &jpeg.Options{Quality: 92})
	}
	if err != nil {
		return nil, logoError("Das Bild kann nicht verarbeitet werden.")
	}
	sum := sha256.Sum256(out.Bytes())
	return &domain.TenantLogo{
		Image: out.Bytes(), ContentType: contentType, Version: hex.EncodeToString(sum[:]),
		Width: scaled.Bounds().Dx(), Height: scaled.Bounds().Dy(),
	}, nil
}

// shrink averages all source pixels of each target pixel; smaller images are copied.
func shrink(source image.Image, side int) *image.NRGBA {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if longest := max(width, height); longest > side {
		width, height = max(1, width*side/longest), max(1, height*side/longest)
	}
	target := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		top, bottom := bounds.Dy()*y/height, bounds.Dy()*(y+1)/height
		for x := range width {
			left, right := bounds.Dx()*x/width, bounds.Dx()*(x+1)/width
			var r, g, b, a, n uint64
			for sy := top; sy < bottom; sy++ {
				for sx := left; sx < right; sx++ {
					pr, pg, pb, pa := source.At(bounds.Min.X+sx, bounds.Min.Y+sy).RGBA()
					r, g, b, a, n = r+uint64(pr), g+uint64(pg), b+uint64(pb), a+uint64(pa), n+1
				}
			}
			if n > 0 {
				target.Set(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(b / n), A: uint16(a / n)})
			}
		}
	}
	return target
}
