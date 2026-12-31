package einvoice

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// attachmentName ist der in Factur-X und ZUGFeRD vorgeschriebene Dateiname.
const attachmentName = "factur-x.xml"

// PDFMeta sind die Angaben für die Metadaten der PDF/A-3-Datei.
type PDFMeta struct {
	Title, Author string
	Created       time.Time
}

var errPDFLayout = errors.New("einvoice: unerwarteter Aufbau der PDF-Datei")

// EmbedXML macht aus einer mit gofpdf erzeugten PDF-Datei eine ZUGFeRD-Rechnung:
// PDF/A-3b mit eingebettetem XML im Profil EN 16931. Alle Schriften müssen in der
// Ausgangsdatei bereits eingebettet sein.
func EmbedXML(pdf, invoice []byte, meta PDFMeta) ([]byte, error) {
	header := bytes.IndexByte(pdf, '\n')
	table := bytes.LastIndex(pdf, []byte("\nxref\n0 "))
	if header < 0 || table < 0 {
		return nil, errPDFLayout
	}
	offsets, err := readOffsets(pdf[table+len("\nxref\n0 "):])
	if err != nil {
		return nil, err
	}
	// Die Binärkennung in der zweiten Zeile ist Pflicht und verschiebt alle Objekte.
	out := bytes.NewBufferString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	shift := out.Len() - (header + 1)
	out.Write(pdf[header+1 : table+1])
	for i := range offsets {
		offsets[i] += shift
	}
	add := func(dictionary string, stream []byte) int {
		offsets = append(offsets, out.Len())
		number := len(offsets)
		fmt.Fprintf(out, "%d 0 obj\n", number)
		if stream == nil {
			fmt.Fprintf(out, "<<%s>>\nendobj\n", dictionary)
			return number
		}
		fmt.Fprintf(out, "<<%s /Length %d>>\nstream\n", dictionary, len(stream))
		out.Write(stream)
		out.WriteString("\nendstream\nendobj\n")
		return number
	}
	created := meta.Created.UTC()
	file := add(fmt.Sprintf("/Type /EmbeddedFile /Subtype /text#2Fxml /Params <</Size %d /ModDate (D:%s+00'00')>>", len(invoice), created.Format("20060102150405")), invoice)
	specification := add(fmt.Sprintf("/Type /Filespec /F (%s) /UF (%[1]s) /AFRelationship /Alternative /Desc (E-Rechnung) /EF <</F %d 0 R /UF %[2]d 0 R>>", attachmentName, file), nil)
	profile := add("/N 3", srgbProfile())
	intent := add(fmt.Sprintf("/Type /OutputIntent /S /GTS_PDFA1 /OutputConditionIdentifier (sRGB) /Info (sRGB) /DestOutputProfile %d 0 R", profile), nil)
	metadata := add("/Type /Metadata /Subtype /XML", xmp(meta))
	catalog := add(fmt.Sprintf("/Type /Catalog /Pages 1 0 R /Metadata %d 0 R /OutputIntents [%d 0 R] /AF [%d 0 R] /Names <</EmbeddedFiles <</Names [(%s) %[3]d 0 R]>>>>", metadata, intent, specification, attachmentName), nil)

	start := out.Len()
	fmt.Fprintf(out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, offset := range offsets {
		fmt.Fprintf(out, "%010d 00000 n \n", offset)
	}
	id := sha256.Sum256(out.Bytes())
	fmt.Fprintf(out, "trailer\n<</Size %d /Root %d 0 R /ID [<%x> <%[3]x>]>>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, catalog, id[:16], start)
	return out.Bytes(), nil
}

// readOffsets liest die Objektpositionen aus der Querverweistabelle.
func readOffsets(table []byte) ([]int, error) {
	lines := strings.Split(string(table), "\n")
	count, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || count < 2 || len(lines) < count+1 {
		return nil, errPDFLayout
	}
	offsets := make([]int, count-1)
	for i := range offsets {
		if offsets[i], err = strconv.Atoi(strings.Split(lines[i+2], " ")[0]); err != nil {
			return nil, errPDFLayout
		}
	}
	return offsets, nil
}

func xmp(meta PDFMeta) []byte {
	created := meta.Created.UTC().Format(time.RFC3339)
	property := func(name, description string) string {
		return `<rdf:li rdf:parseType="Resource"><pdfaProperty:name>` + name + `</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>` + description + `</pdfaProperty:description></rdf:li>`
	}
	return []byte(`<?xpacket begin="` + "\ufeff" + `" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description rdf:about="" xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/"><pdfaid:part>3</pdfaid:part><pdfaid:conformance>B</pdfaid:conformance></rdf:Description>
<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title><rdf:Alt><rdf:li xml:lang="x-default">` + escape(meta.Title) + `</rdf:li></rdf:Alt></dc:title><dc:creator><rdf:Seq><rdf:li>` + escape(meta.Author) + `</rdf:li></rdf:Seq></dc:creator></rdf:Description>
<rdf:Description rdf:about="" xmlns:xmp="http://ns.adobe.com/xap/1.0/"><xmp:CreatorTool>CrateDesk</xmp:CreatorTool><xmp:CreateDate>` + created + `</xmp:CreateDate><xmp:ModifyDate>` + created + `</xmp:ModifyDate></rdf:Description>
<rdf:Description rdf:about="" xmlns:pdfaExtension="http://www.aiim.org/pdfa/ns/extension/" xmlns:pdfaSchema="http://www.aiim.org/pdfa/ns/schema#" xmlns:pdfaProperty="http://www.aiim.org/pdfa/ns/property#"><pdfaExtension:schemas><rdf:Bag><rdf:li rdf:parseType="Resource"><pdfaSchema:schema>Factur-X PDFA Extension Schema</pdfaSchema:schema><pdfaSchema:namespaceURI>` + nsFacturX + `</pdfaSchema:namespaceURI><pdfaSchema:prefix>fx</pdfaSchema:prefix><pdfaSchema:property><rdf:Seq>` +
		property("DocumentFileName", "name of the embedded XML invoice file") + property("DocumentType", "INVOICE") +
		property("Version", "version of the Factur-X XML schema") + property("ConformanceLevel", "conformance level of the embedded Factur-X data") +
		`</rdf:Seq></pdfaSchema:property></rdf:li></rdf:Bag></pdfaExtension:schemas></rdf:Description>
<rdf:Description rdf:about="" xmlns:fx="` + nsFacturX + `"><fx:DocumentType>INVOICE</fx:DocumentType><fx:DocumentFileName>` + attachmentName + `</fx:DocumentFileName><fx:Version>1.0</fx:Version><fx:ConformanceLevel>EN 16931</fx:ConformanceLevel></rdf:Description>
</rdf:RDF></x:xmpmeta>
<?xpacket end="w"?>`)
}

const nsFacturX = "urn:factur-x:pdfa:CrossIndustryDocument:invoice:1p0#"
