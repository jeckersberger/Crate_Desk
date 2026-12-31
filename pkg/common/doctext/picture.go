package doctext

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

const (
	maxPixels = 80_000_000 // larger than any phone photo; protects the memory
	workSize  = 2600       // longest side for the recognition
	longSlip  = 4200       // a till receipt is narrow and long
)

// grayPicture turns a photo upright and into shades of gray in a sensible size.
func grayPicture(content []byte) (*image.Gray, error) {
	config, kind, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || config.Width < 1 || config.Height < 1 {
		return nil, fmt.Errorf("%w: picture", ErrUnreadable)
	}
	if config.Width*config.Height > maxPixels {
		return nil, fmt.Errorf("%w: picture too large", ErrUnreadable)
	}
	var picture image.Image
	if kind == "png" {
		picture, err = png.Decode(bytes.NewReader(content))
	} else {
		picture, err = jpeg.Decode(bytes.NewReader(content))
	}
	if err != nil {
		return nil, fmt.Errorf("%w: picture: %v", ErrUnreadable, err)
	}
	return evenLight(shrink(picture, orientation(content))), nil
}

// shrink averages the picture down and applies the turn that the camera noted.
func shrink(picture image.Image, turn int) *image.Gray {
	bounds := picture.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	long, short := max(width, height), min(width, height)
	limit := workSize
	if long > 2*short {
		limit = longSlip
	}
	step := max(1, (long+limit-1)/limit)
	light := lightness(picture)
	w, h := max(1, width/step), max(1, height/step)
	small := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			sum, count := 0, 0
			for dy := range step {
				for dx := range step {
					if px, py := x*step+dx, y*step+dy; px < width && py < height {
						sum += int(light(bounds.Min.X+px, bounds.Min.Y+py))
						count++
					}
				}
			}
			small.Pix[y*small.Stride+x] = uint8(sum / count)
		}
	}
	return rotate(small, turn)
}

func lightness(picture image.Image) func(x, y int) uint8 {
	switch p := picture.(type) {
	case *image.YCbCr:
		return func(x, y int) uint8 { return p.Y[p.YOffset(x, y)] }
	case *image.Gray:
		return func(x, y int) uint8 { return p.GrayAt(x, y).Y }
	}
	return func(x, y int) uint8 {
		r, g, b, a := picture.At(x, y).RGBA()
		white := 0xffff - a // transparent parts are paper
		return color.GrayModel.Convert(color.RGBA64{R: uint16(r + white), G: uint16(g + white), B: uint16(b + white), A: 0xffff}).(color.Gray).Y
	}
}

// rotate applies an EXIF orientation from 1 to 8.
func rotate(p *image.Gray, turn int) *image.Gray {
	if turn < 2 || turn > 8 {
		return p
	}
	w, h := p.Rect.Dx(), p.Rect.Dy()
	outW, outH := w, h
	if turn >= 5 {
		outW, outH = h, w
	}
	out := image.NewGray(image.Rect(0, 0, outW, outH))
	for y := range h {
		for x := range w {
			var tx, ty int
			switch turn {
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
			out.Pix[ty*out.Stride+tx] = p.Pix[y*p.Stride+x]
		}
	}
	return out
}

// evenLight removes shadows: every spot is compared with the paper around it.
func evenLight(p *image.Gray) *image.Gray {
	const tile = 32
	w, h := p.Rect.Dx(), p.Rect.Dy()
	cols, rows := (w+tile-1)/tile, (h+tile-1)/tile
	paper := make([]int, cols*rows)
	for row := range rows {
		for col := range cols {
			paper[row*cols+col] = brightest(p, col*tile, row*tile, tile)
		}
	}
	at := func(col, row int) int { return paper[min(max(row, 0), rows-1)*cols+min(max(col, 0), cols-1)] }
	// Dark print covering a whole tile must not count as paper.
	smooth := make([]int, len(paper))
	for row := range rows {
		for col := range cols {
			best := 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					best = max(best, at(col+dx, row+dy))
				}
			}
			smooth[row*cols+col] = max(best, 40)
		}
	}
	paper = smooth
	for y := range h {
		for x := range w {
			// Blend between the four nearest tiles, otherwise their edges would look like lines.
			fx, fy := x-tile/2, y-tile/2
			col, row := floorDiv(fx, tile), floorDiv(fy, tile)
			rx, ry := fx-col*tile, fy-row*tile
			top := at(col, row)*(tile-rx) + at(col+1, row)*rx
			bottom := at(col, row+1)*(tile-rx) + at(col+1, row+1)*rx
			around := max((top*(tile-ry)+bottom*ry)/(tile*tile), 1)
			i := y*p.Stride + x
			p.Pix[i] = uint8(min(int(p.Pix[i])*245/around, 255))
		}
	}
	return p
}

func floorDiv(a, b int) int {
	if a < 0 {
		return -((-a + b - 1) / b)
	}
	return a / b
}

// brightest is the brightness that nine out of ten points of a tile do not exceed.
func brightest(p *image.Gray, left, top, size int) int {
	var histogram [256]int
	total := 0
	for y := top; y < min(top+size, p.Rect.Dy()); y++ {
		for x := left; x < min(left+size, p.Rect.Dx()); x++ {
			histogram[p.Pix[y*p.Stride+x]]++
			total++
		}
	}
	for value, seen := 255, 0; value > 0; value-- {
		if seen += histogram[value]; seen*10 >= total {
			return value
		}
	}
	return 0
}

// orientation reads from the photo how the camera was held; 1 means upright.
func orientation(content []byte) int {
	if len(content) < 4 || content[0] != 0xff || content[1] != 0xd8 {
		return 1
	}
	for at := 2; at+4 <= len(content) && content[at] == 0xff; {
		kind, size := content[at+1], int(binary.BigEndian.Uint16(content[at+2:]))
		if kind == 0xda || size < 2 || at+2+size > len(content) {
			return 1
		}
		if part := content[at+4 : at+2+size]; kind == 0xe1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")) {
			return exifOrientation(part[6:])
		}
		at += 2 + size
	}
	return 1
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if tiff[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int(order.Uint32(tiff[4:]))
	if at < 8 || at+2 > len(tiff) {
		return 1
	}
	for i := range int(order.Uint16(tiff[at:])) {
		entry := at + 2 + 12*i
		if entry+12 > len(tiff) {
			return 1
		}
		if order.Uint16(tiff[entry:]) == 0x0112 {
			if turn := int(order.Uint16(tiff[entry+8:])); turn >= 1 && turn <= 8 {
				return turn
			}
			return 1
		}
	}
	return 1
}

// pgm is the simplest picture format; the recognition reads it directly.
func pgm(p *image.Gray) []byte {
	w, h := p.Rect.Dx(), p.Rect.Dy()
	out := make([]byte, 0, w*h+32)
	out = fmt.Appendf(out, "P5\n%d %d\n255\n", w, h)
	for y := range h {
		out = append(out, p.Pix[y*p.Stride:y*p.Stride+w]...)
	}
	return out
}
