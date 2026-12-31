package application

import (
	"bytes"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestPhotoImageActualDecodeAndLimits(t *testing.T) {
	var pngBytes, jpegBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 3, 2)), nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw  []byte
		mime string
	}{{pngBytes.Bytes(), "image/png"}, {jpegBytes.Bytes(), "image/jpeg"}} {
		result, err := ValidatePhotoImage(tc.raw, tc.mime)
		if err != nil || result.Width != 3 || result.Height != 2 || !bytes.Equal(result.Bytes, tc.raw) {
			t.Fatal("valid original rejected", err)
		}
	}
	invalid := []struct {
		raw  []byte
		mime string
	}{{pngBytes.Bytes(), "image/jpeg"}, {jpegBytes.Bytes(), "image/png"}, {[]byte("not image"), "image/png"}, {pngBytes.Bytes()[:30], "image/png"}, {pngBytes.Bytes(), "text/plain"}, {pngBytes.Bytes(), "image/png;charset=utf-8"}, {make([]byte, domain.PhotoMaxBytes+1), "image/png"}}
	for _, size := range []image.Rectangle{image.Rect(0, 0, 4097, 1), image.Rect(0, 0, 4096, 4096)} {
		var large bytes.Buffer
		if err := png.Encode(&large, image.NewGray(size)); err != nil {
			t.Fatal(err)
		}
		invalid = append(invalid, struct {
			raw  []byte
			mime string
		}{large.Bytes(), "image/png"})
	}
	for _, tc := range invalid {
		if _, err := ValidatePhotoImage(tc.raw, tc.mime); err == nil {
			t.Fatal("invalid image accepted", tc.mime, len(tc.raw))
		}
	}
}
