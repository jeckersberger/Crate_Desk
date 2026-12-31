package doctext

import (
	"context"
	"errors"
	"image"
	"os"
	"regexp"
)

// sureText is the confidence from which a second try would not find more.
const sureText = 80

// readPicture recognises the text of a photo or of a scanned page.
func readPicture(ctx context.Context, content []byte) ([]Line, error) {
	picture, err := grayPicture(content)
	if err != nil {
		return nil, err
	}
	var lines []Line
	err = withFile("in.pgm", pgm(picture), func(file string) error {
		if turn := lying(ctx, file); turn != 1 {
			picture = rotate(picture, turn)
			if err := os.WriteFile(file, pgm(picture), 0o600); err != nil {
				return err
			}
		}
		// Sharp print is read best as it is, grainy photos only after smoothing.
		words, err := recognise(ctx, file, "-c", "thresholding_method=2")
		if err != nil {
			return err
		}
		if quality, letters := sureness(words); quality < sureText || letters < 40 {
			if err := os.WriteFile(file, pgm(smooth(picture)), 0o600); err != nil {
				return err
			}
			again, err := recognise(ctx, file)
			if err != nil {
				return err
			}
			if sureLetters(again) > sureLetters(words) {
				words = again
			}
		}
		lines = rows(words)
		return nil
	})
	return lines, err
}

func recognise(ctx context.Context, file string, options ...string) ([]box, error) {
	table, err := run(ctx, scanTimeout, "tesseract", append([]string{file, "stdout", "-l", "deu", "--psm", "4"}, append(options, "tsv")...)...)
	return parseTSV(table), err
}

var turnPattern = regexp.MustCompile(`(?s)Rotate: (\d+).*Orientation confidence: ([\d.]+)`)

// lying finds out whether the page lies on its side or upside down and names
// the EXIF orientation that corrects it. Without a clear result it stays as it is.
func lying(ctx context.Context, file string) int {
	report, err := run(ctx, scanTimeout, "tesseract", file, "stdout", "--psm", "0")
	if errors.Is(err, ErrUnavailable) || err != nil {
		return 1
	}
	found := turnPattern.FindStringSubmatch(report)
	if found == nil || len(found[2]) < 2 || found[2][:2] == "0." {
		return 1
	}
	switch found[1] {
	case "90":
		return 6
	case "180":
		return 3
	case "270":
		return 8
	}
	return 1
}

func sureness(words []box) (quality float64, letters int) {
	sum := 0.0
	for _, w := range words {
		count := countLetters(w.text)
		sum += w.confidence * float64(count)
		letters += count
	}
	return sum / float64(max(letters, 1)), letters
}

func sureLetters(words []box) int {
	count := 0
	for _, w := range words {
		if w.confidence >= 60 {
			count += countLetters(w.text)
		}
	}
	return count
}

// smooth averages every point with its neighbours, which removes the grain of dark photos.
func smooth(p *image.Gray) *image.Gray {
	out := image.NewGray(p.Rect)
	w, h := p.Rect.Dx(), p.Rect.Dy()
	for y := range h {
		for x := range w {
			sum, count := 0, 0
			for b := max(y-1, 0); b <= min(y+1, h-1); b++ {
				for a := max(x-1, 0); a <= min(x+1, w-1); a++ {
					sum += int(p.Pix[b*p.Stride+a])
					count++
				}
			}
			out.Pix[y*out.Stride+x] = uint8(sum / count)
		}
	}
	return out
}
