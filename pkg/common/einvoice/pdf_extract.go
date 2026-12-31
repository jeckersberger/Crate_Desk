package einvoice

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
)

// Grenzen beim Auspacken: je Datenstrom und insgesamt, gegen Dekompressionsbomben.
const (
	maxPDFStreams = 20_000
	maxPDFTotal   = 100 << 20
)

var errNoEInvoice = errors.New("die PDF-Datei enthält keine E-Rechnung (kein lesbares ZUGFeRD-, Factur-X- oder XRechnung-XML)")

// extractXML sucht die eingebettete Rechnung. Datenströme stehen in PDF immer
// direkt in der Datei, deshalb genügt es, sie der Reihe nach zu prüfen; Skripte,
// Verweise und andere Inhalte der Datei werden nie ausgewertet.
func extractXML(content []byte) ([]byte, error) {
	if bytes.Contains(content, []byte("/Encrypt")) {
		return nil, errors.New("die PDF-Datei ist verschlüsselt; bitte eine unverschlüsselte Fassung oder die XML-Datei hochladen")
	}
	total, position := 0, 0
	for count := 0; count < maxPDFStreams; count++ {
		found := bytes.Index(content[position:], []byte("stream"))
		if found < 0 {
			return nil, errNoEInvoice
		}
		start := position + found
		position = start + len("stream")
		if start >= 3 && string(content[start-3:start]) == "end" {
			continue
		}
		body := position
		if bytes.HasPrefix(content[body:], []byte("\r\n")) {
			body += 2
		} else if bytes.HasPrefix(content[body:], []byte("\n")) {
			body++
		} else {
			continue
		}
		head := content[max(0, start-2048):start]
		if object := bytes.LastIndex(head, []byte(" obj")); object >= 0 {
			head = head[object:]
		}
		// Bilder, Schriften und Seiteninhalte müssen nicht entpackt werden.
		if bytes.Contains(head, []byte("/Image")) || bytes.Contains(head, []byte("/Length1")) || bytes.Contains(head, []byte("/ObjStm")) {
			continue
		}
		raw := readStream(content[body:], head)
		if total += len(raw); total > maxPDFTotal {
			return nil, errors.New("die PDF-Datei ist zu umfangreich")
		}
		if isInvoiceXML(raw) {
			return raw, nil
		}
	}
	return nil, errNoEInvoice
}

func readStream(content, head []byte) []byte {
	if bytes.Contains(head, []byte("/FlateDecode")) || bytes.Contains(head, []byte("/Fl ")) {
		inflater, err := zlib.NewReader(bytes.NewReader(content))
		if err != nil {
			return nil
		}
		defer inflater.Close()
		// Eine falsche Prüfsumme am Ende stört nicht: Das XML wird danach streng gelesen.
		raw, _ := io.ReadAll(io.LimitReader(inflater, maxXMLBytes+1))
		return raw
	}
	if bytes.Contains(head, []byte("/Filter")) {
		return nil
	}
	// Ohne Ende zählt der ganze Rest zur Gesamtgrenze; so bleibt die Suche begrenzt.
	if end := bytes.Index(content, []byte("endstream")); end >= 0 {
		content = content[:end]
	}
	return bytes.TrimRight(content, "\r\n")
}

func isInvoiceXML(raw []byte) bool {
	start := bytes.TrimLeft(bytes.TrimPrefix(raw[:min(len(raw), 8192)], []byte("\xef\xbb\xbf")), " \t\r\n")
	if !bytes.HasPrefix(start, []byte("<")) {
		return false
	}
	return bytes.Contains(start, []byte(nsCII)) || bytes.Contains(start, []byte(nsUBLInvoice)) || bytes.Contains(start, []byte(nsUBLCredit))
}
