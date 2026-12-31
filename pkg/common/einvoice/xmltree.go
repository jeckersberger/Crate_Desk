package einvoice

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Grenzen für fremde XML-Dateien.
const (
	maxXMLBytes = 10 << 20
	maxXMLDepth = 60
	maxXMLNodes = 200_000
)

// node ist ein Element ohne Präfix; space ist der Namensraum.
type node struct {
	space, name, text string
	raw               []byte
	attributes        map[string]string
	children          []*node
}

var errUnsafeXML = errors.New("die XML-Datei enthält eine Dokumenttyp-Definition; solche Dateien werden aus Sicherheitsgründen abgelehnt")

// parseTree liest XML in einen Baum. Dokumenttyp-Definitionen und damit interne
// wie externe Entitäten werden abgelehnt; nachgeladen wird nie etwas.
func parseTree(raw []byte) (*node, error) {
	if len(raw) > maxXMLBytes {
		return nil, errors.New("die XML-Datei ist zu groß (höchstens 10 MB)")
	}
	decoder := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	decoder.CharsetReader = readCharset
	root := &node{}
	stack, count := []*node{root}, 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("die XML-Datei ist fehlerhaft und kann nicht gelesen werden")
		}
		switch token := token.(type) {
		case xml.Directive:
			return nil, errUnsafeXML
		case xml.StartElement:
			if count++; count > maxXMLNodes || len(stack) > maxXMLDepth {
				return nil, errors.New("die XML-Datei ist zu umfangreich oder zu tief verschachtelt")
			}
			child := &node{space: token.Name.Space, name: token.Name.Local, attributes: map[string]string{}}
			for _, attribute := range token.Attr {
				child.attributes[attribute.Name.Local] = attribute.Value
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, child)
			stack = append(stack, child)
		case xml.EndElement:
			top := stack[len(stack)-1]
			top.text, top.raw = cleanText(string(top.raw)), nil
			stack = stack[:len(stack)-1]
		case xml.CharData:
			// Text zählt nur in Elementen ohne Kinder; das vermeidet quadratischen Aufwand.
			if top := stack[len(stack)-1]; len(stack) > 1 && len(top.children) == 0 {
				top.raw = append(top.raw, token...)
			}
		}
	}
	if len(root.children) != 1 || len(stack) != 1 {
		return nil, errors.New("die XML-Datei ist unvollständig")
	}
	return root.children[0], nil
}

func readCharset(charset string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(charset) {
	case "utf-8", "utf8", "us-ascii":
		return input, nil
	case "iso-8859-1", "windows-1252":
		return charmap.Windows1252.NewDecoder().Reader(input), nil
	case "iso-8859-15":
		return charmap.ISO8859_15.NewDecoder().Reader(input), nil
	}
	return nil, errors.New("unbekannte Zeichenkodierung")
}

// cleanText entfernt Zeichen, die weder Datenbank noch Anzeige verträgt.
func cleanText(value string) string {
	if !utf8.ValidString(value) {
		value = strings.ToValidUTF8(value, "\uFFFD")
	}
	return strings.TrimSpace(strings.Map(func(char rune) rune {
		if char < ' ' && char != '\n' && char != '\t' || char == 0x7f || char >= 0x202a && char <= 0x202e || char >= 0x2066 && char <= 0x2069 {
			return -1
		}
		return char
	}, value))
}

// all sammelt Elemente zu einem Pfad aus Elementnamen ("A/B").
func (n *node) all(path string) []*node {
	current := []*node{n}
	for _, name := range strings.Split(path, "/") {
		var next []*node
		for _, parent := range current {
			if parent == nil {
				continue
			}
			for _, child := range parent.children {
				if child.name == name {
					next = append(next, child)
				}
			}
		}
		current = next
	}
	return current
}

func (n *node) first(path string) *node {
	if found := n.all(path); len(found) > 0 {
		return found[0]
	}
	return nil
}

func (n *node) get(path string) string {
	if found := n.first(path); found != nil {
		return found.text
	}
	return ""
}

func (n *node) attr(name string) string {
	if n == nil {
		return ""
	}
	return cleanText(n.attributes[name])
}
