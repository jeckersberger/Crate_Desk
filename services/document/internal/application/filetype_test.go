package application

import (
	"archive/zip"
	"bytes"
	"testing"
)

func zipWith(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write([]byte(content))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestDetectFileType(t *testing.T) {
	word := zipWith(t, map[string]string{"[Content_Types].xml": "x", "word/document.xml": "x"})
	macro := zipWith(t, map[string]string{"[Content_Types].xml": "x", "word/document.xml": "x", "word/vbaProject.bin": "x"})
	odt := zipWith(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument.text"})
	for _, tc := range []struct {
		name    string
		content []byte
		want    bool
	}{
		{"a.pdf", []byte("%PDF-1.4"), true},
		{"a.PDF", []byte("%PDF-1.4"), true},
		{"a.png", []byte("%PDF-1.4"), false},
		{"a.png", []byte("\x89PNG\r\n\x1a\nrest"), true},
		{"a.docx", word, true},
		{"a.xlsx", word, false},
		{"a.docx", macro, false},
		{"a.odt", odt, true},
		{"a.csv", []byte("Name;Ort\nJörg;Köln\n"), true},
		{"a.txt", []byte("MZ\x00\x01"), false},
		{"a.exe", []byte("MZ"), false},
		{"a.svg", []byte("<svg/>"), false},
		{"ohne", []byte("text"), false},
	} {
		if _, got := detectFileType(tc.name, tc.content); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCleanFileName(t *testing.T) {
	for input, want := range map[string]string{
		"../../etc/passwd": "passwd", `C:\temp\Plan.pdf`: "Plan.pdf", "a\x00b\u202e.pdf": "ab.pdf", " Prüfung.pdf ": "Prüfung.pdf",
	} {
		if got := cleanFileName(input); got != want {
			t.Errorf("%q: got %q, want %q", input, got, want)
		}
	}
}
