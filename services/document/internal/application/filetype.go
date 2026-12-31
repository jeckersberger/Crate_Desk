package application

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"path"
	"strings"
	"unicode/utf8"
)

// detectFileType derives the media type from the bytes and requires the file
// extension to match it. The type sent by the browser is never trusted.
func detectFileType(name string, content []byte) (string, bool) {
	extension := strings.ToLower(path.Ext(name))
	switch extension {
	case ".pdf":
		return "application/pdf", bytes.HasPrefix(content, []byte("%PDF-"))
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		want := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}[extension]
		return want, http.DetectContentType(content) == want
	case ".txt":
		return "text/plain; charset=utf-8", isPlainText(content)
	case ".csv":
		return "text/csv; charset=utf-8", isPlainText(content)
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document", isOfficeOpenXML(content, "word/")
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", isOfficeOpenXML(content, "xl/")
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation", isOfficeOpenXML(content, "ppt/")
	case ".odt":
		return "application/vnd.oasis.opendocument.text", isOpenDocument(content, "application/vnd.oasis.opendocument.text")
	case ".ods":
		return "application/vnd.oasis.opendocument.spreadsheet", isOpenDocument(content, "application/vnd.oasis.opendocument.spreadsheet")
	default:
		return "", false
	}
}

func isPlainText(content []byte) bool {
	if !utf8.Valid(content) {
		return false
	}
	for _, b := range content {
		if b == 0x7f || (b < 0x20 && b != '\n' && b != '\r' && b != '\t') {
			return false
		}
	}
	return true
}

func isOfficeOpenXML(content []byte, folder string) bool {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return false
	}
	hasTypes, hasFolder := false, false
	for _, file := range archive.File {
		name := strings.ToLower(file.Name)
		if strings.HasSuffix(name, "vbaproject.bin") {
			return false
		}
		hasTypes = hasTypes || name == "[content_types].xml"
		hasFolder = hasFolder || strings.HasPrefix(name, folder)
	}
	return hasTypes && hasFolder
}

func isOpenDocument(content []byte, mediaType string) bool {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return false
	}
	matches := false
	for _, file := range archive.File {
		if strings.HasPrefix(file.Name, "Basic/") {
			return false
		}
		if file.Name != "mimetype" {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return false
		}
		value, err := io.ReadAll(io.LimitReader(reader, 200))
		_ = reader.Close()
		matches = err == nil && string(value) == mediaType
	}
	return matches
}
