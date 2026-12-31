package application

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/webp"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

const (
	largePhotoSide     = 1600
	thumbnailPhotoSide = 320
	minPhotoSide       = 32
	maxPhotoSide       = 16_000
	// Ordinary camera JPEGs decode in about 1.5 bytes per pixel. Every other
	// kind needs several times more memory and gets the smaller limit.
	maxCameraPixels = 50_000_000
	maxPhotoPixels  = 16_000_000
	// maxPhotoScans stops JPEG files that repeat tiny progressive scans to burn CPU.
	maxPhotoScans = 64
)

// photoDecoding admits one image at a time, which bounds the memory of the service.
var photoDecoding = make(chan struct{}, 1)

// preparePhoto accepts JPEG, PNG and WebP by content and returns two freshly
// encoded versions. Metadata such as the GPS position and anything else in the
// upload is dropped; the camera orientation is applied to the pixels.
func preparePhoto(ctx context.Context, data []byte) (domain.PhotoImages, error) {
	var none domain.PhotoImages
	if len(data) == 0 {
		return none, domain.ErrPhotoEmpty
	}
	if len(data) > domain.MaxPhotoSize {
		return none, domain.ErrPhotoTooLarge
	}
	decode, config, orientation, limit := jpeg.Decode, jpeg.DecodeConfig, 1, maxPhotoPixels
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		if bytes.Count(data, []byte{0xff, 0xda}) > maxPhotoScans {
			return none, domain.ErrPhotoDamaged
		}
		var baseline bool
		if orientation, baseline = readJPEGHeader(data); baseline {
			limit = maxCameraPixels
		}
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		decode, config = png.Decode, png.DecodeConfig
	case len(data) > 16 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		decode, config, orientation = webp.Decode, webp.DecodeConfig, readWebPOrientation(data)
	default:
		return none, domain.ErrPhotoType
	}
	size, err := config(bytes.NewReader(data))
	if err != nil {
		return none, domain.ErrPhotoDamaged
	}
	if size.Width > maxPhotoSide || size.Height > maxPhotoSide || size.Width*size.Height > limit {
		return none, domain.ErrPhotoPixels
	}
	if size.Width < minPhotoSide || size.Height < minPhotoSide {
		return none, domain.ErrPhotoTooSmall
	}

	select {
	case photoDecoding <- struct{}{}:
		defer func() { <-photoDecoding }()
	case <-ctx.Done():
		return none, ctx.Err()
	}
	source, err := decode(bytes.NewReader(data))
	if err != nil {
		return none, domain.ErrPhotoDamaged
	}
	large := orient(shrinkPhoto(source, largePhotoSide), orientation)
	images := domain.PhotoImages{Width: large.Bounds().Dx(), Height: large.Bounds().Dy()}
	if images.Large, err = encodePhoto(large, 85); err != nil {
		return none, err
	}
	images.Thumbnail, err = encodePhoto(shrinkPhoto(large, thumbnailPhotoSide), 80)
	return images, err
}

func encodePhoto(img image.Image, quality int) ([]byte, error) {
	var out bytes.Buffer
	err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality})
	return out.Bytes(), err
}

// shrinkPhoto averages the exact source area of each target pixel on a white
// background. It reads one row at a time and never enlarges.
func shrinkPhoto(source image.Image, side int) *image.RGBA {
	from := source.Bounds()
	sw, sh := from.Dx(), from.Dy()
	dw, dh := sw, sh
	if longest := max(sw, sh); longest > side {
		dw, dh = max(1, (sw*side+longest/2)/longest), max(1, (sh*side+longest/2)/longest)
	}
	target := image.NewRGBA(image.Rect(0, 0, dw, dh))
	white := image.NewUniform(color.White)
	if dw == sw && dh == sh {
		draw.Draw(target, target.Bounds(), white, image.Point{}, draw.Src)
		draw.Draw(target, target.Bounds(), source, from.Min, draw.Over)
		return target
	}

	row := image.NewRGBA(image.Rect(0, 0, sw, 1))
	line, sums := make([]uint64, dw*3), make([]uint64, dw*3)
	total := uint64(sw) * uint64(sh)
	dy := 0
	// Distances are counted in units of 1/dh (1/dw) source pixels: a source row
	// covers dh units, a target row covers sh units.
	for sy := range sh {
		draw.Draw(row, row.Bounds(), white, image.Point{}, draw.Src)
		draw.Draw(row, row.Bounds(), source, image.Pt(from.Min.X, from.Min.Y+sy), draw.Over)
		averageRow(row.Pix, line, sw, dw)
		start, end := sy*dh, (sy+1)*dh
		for start < end {
			edge := min(end, (dy+1)*sh)
			weight := uint64(edge - start)
			for i, value := range line {
				sums[i] += value * weight
			}
			if start = edge; edge == (dy+1)*sh {
				pixels := target.Pix[dy*target.Stride:]
				for x := range dw {
					for c := range 3 {
						pixels[x*4+c] = uint8((sums[x*3+c] + total/2) / total)
					}
					pixels[x*4+3] = 0xff
				}
				clear(sums)
				dy++
			}
		}
	}
	return target
}

// averageRow writes the weighted sums of one source row to line.
func averageRow(pixels []uint8, line []uint64, sw, dw int) {
	clear(line)
	dx := 0
	for sx := range sw {
		r, g, b := uint64(pixels[sx*4]), uint64(pixels[sx*4+1]), uint64(pixels[sx*4+2])
		start, end := sx*dw, (sx+1)*dw
		for start < end {
			edge := min(end, (dx+1)*sw)
			weight := uint64(edge - start)
			line[dx*3] += r * weight
			line[dx*3+1] += g * weight
			line[dx*3+2] += b * weight
			if start = edge; edge == (dx+1)*sw {
				dx++
			}
		}
	}
}

// orient turns the pixels upright for the EXIF orientations 2 to 8.
func orient(source *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return source
	}
	w, h := source.Bounds().Dx(), source.Bounds().Dy()
	tw, th := w, h
	if orientation >= 5 {
		tw, th = h, w
	}
	target := image.NewRGBA(image.Rect(0, 0, tw, th))
	for y := range h {
		for x := range w {
			var tx, ty int
			switch orientation {
			case 2:
				tx, ty = w-1-x, y
			case 3:
				tx, ty = w-1-x, h-1-y
			case 4:
				tx, ty = x, h-1-y
			case 5:
				tx, ty = y, x
			case 6:
				tx, ty = h-1-y, x
			case 7:
				tx, ty = h-1-y, w-1-x
			case 8:
				tx, ty = y, w-1-x
			}
			copy(target.Pix[target.PixOffset(tx, ty):], source.Pix[source.PixOffset(x, y):source.PixOffset(x, y)+4])
		}
	}
	return target
}
