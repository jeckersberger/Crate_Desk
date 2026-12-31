// Package doctext reads the text of documents on this server. Nothing leaves the machine.
package doctext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unicode"
)

var (
	// ErrUnavailable means that the reading program is not installed.
	ErrUnavailable = errors.New("doctext: program not installed")
	// ErrUnreadable means that the document is damaged, protected or takes too long to read.
	ErrUnreadable = errors.New("doctext: document not readable")
)

const (
	readTimeout = 20 * time.Second
	scanTimeout = 60 * time.Second
	scanPages   = 3
	maxPages    = 200
	maxOutput   = 8 << 20
)

// IsPDF reports whether the content is a PDF; some producers put a few bytes before the header.
func IsPDF(content []byte) bool {
	return bytes.Contains(content[:min(len(content), 1024)], []byte("%PDF-"))
}

// PDFText returns the text of a PDF with its columns kept apart by spaces. It is
// empty for scanned pages. Pages are separated by form feeds.
func PDFText(ctx context.Context, content []byte) (string, error) {
	var text string
	err := withFile("in.pdf", content, func(file string) (err error) {
		text, err = pdfText(ctx, file)
		return err
	})
	return text, err
}

func pdfText(ctx context.Context, file string) (string, error) {
	return run(ctx, readTimeout, "pdftotext", "-layout", "-enc", "UTF-8", "-l", fmt.Sprint(maxPages), file, "-")
}

// scans keeps a few large photos from occupying the whole server.
var scans = make(chan struct{}, 2)

// Read returns the text of a PDF, a JPEG or a PNG. Pictures and scanned pages
// go through text recognition; of a scanned PDF only the first pages are read.
func Read(ctx context.Context, content []byte) (Document, error) {
	if !IsPDF(content) {
		ctx, done, err := scanTurn(ctx)
		if err != nil {
			return Document{}, err
		}
		defer done()
		lines, err := readPicture(ctx, content)
		return Document{Lines: lines, Scanned: true}, err
	}
	var doc Document
	err := withFile("in.pdf", content, func(file string) error {
		text, err := pdfText(ctx, file)
		if err != nil {
			return err
		}
		if countLetters(text) >= 40 {
			doc.Lines = textLines(text)
			return nil
		}
		ctx, done, err := scanTurn(ctx)
		if err != nil {
			return err
		}
		defer done()
		doc.Scanned = true
		pages := filepath.Join(filepath.Dir(file), "page")
		if _, err := run(ctx, scanTimeout, "pdftoppm", "-gray", "-png", "-l", fmt.Sprint(scanPages), "-scale-to", fmt.Sprint(workSize), file, pages); err != nil {
			return err
		}
		found, err := filepath.Glob(pages + "*.png")
		if err != nil {
			return fmt.Errorf("doctext: %w", err)
		}
		for _, page := range found {
			picture, err := os.ReadFile(page)
			if err != nil {
				return fmt.Errorf("doctext: %w", err)
			}
			lines, err := readPicture(ctx, picture)
			if err != nil {
				return err
			}
			doc.Lines = append(doc.Lines, lines...)
		}
		return nil
	})
	return doc, err
}

func scanTurn(ctx context.Context) (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	select {
	case scans <- struct{}{}:
		return ctx, func() { <-scans; cancel() }, nil
	case <-ctx.Done():
		cancel()
		return nil, nil, fmt.Errorf("%w: too busy", ErrUnreadable)
	}
}

func countLetters(text string) int {
	count := 0
	for _, char := range text {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			count++
		}
	}
	return count
}

func withFile(name string, content []byte, use func(file string) error) error {
	dir, err := os.MkdirTemp("", "doctext-")
	if err != nil {
		return fmt.Errorf("doctext: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, content, 0o600); err != nil {
		return fmt.Errorf("doctext: %w", err)
	}
	return use(file)
}

func run(ctx context.Context, limit time.Duration, program string, args ...string) (string, error) {
	path, err := exec.LookPath(program)
	if err != nil {
		return "", ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out := &limited{}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout, cmd.WaitDelay = out, time.Second
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrUnreadable, program, err)
	}
	return out.String(), nil
}

// limited stops a program that produces more output than any real document.
type limited struct{ bytes.Buffer }

func (l *limited) Write(p []byte) (int, error) {
	if l.Len()+len(p) > maxOutput {
		return 0, errors.New("too much output")
	}
	return l.Buffer.Write(p)
}
