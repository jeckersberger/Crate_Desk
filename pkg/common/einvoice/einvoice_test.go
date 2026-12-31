package einvoice

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func full() *Document {
	return &Document{
		Format: FormatXRechnung, Number: "RE-1", TypeCode: TypeInvoice, IssueDate: "2026-03-01", DueDate: "2026-03-31", DeliveryDate: "2026-02-27", Currency: "EUR",
		BuyerReference: "04011000-1234512345-06", OrderReference: "PO-1", Notes: []string{"Grüße & <mehr>"}, Terms: "Zahlbar in 30 Tagen",
		Seller: Party{ID: "1", Name: "Muster GmbH", LegalInfo: "HRB 1", Street: "Weg 1", Zip: "12345", City: "Ort", Country: "DE", VatID: "DE123456789", TaxNumber: "12/345",
			ContactName: "Erika Muster", ContactPhone: "+49 30 1", ContactEmail: "a@example.com", Address: "a@example.com", AddressScheme: "EM"},
		Buyer:     Party{Name: "Stadt Köln", Street: "Platz 2", Extra: "Zimmer 3", Zip: "50667", City: "Köln", Country: "DE", Address: "04011000-1234512345-06", AddressScheme: "0204"},
		Preceding: []Reference{{"RE-0", "2026-01-01"}},
		Payment:   Payment{Code: "58", Reference: "RE-1", IBAN: "DE02120300000000202051", AccountName: "Muster GmbH", BIC: "BYLADEM1001"},
		Lines: []Line{{ID: "1", Name: "Licht", Description: "mit Kabel", Quantity: "3", UnitCode: "DAY", UnitPrice: "100.00", Category: "S", Rate: 1900,
			Allowances: []Allowance{{Percent: 1000, Base: 30000, Amount: 3000, Reason: "Rabatt"}}, Net: 27000}},
		Allowances: []Allowance{{Percent: 1000, Base: 27000, Amount: 2700, Reason: "Gesamtrabatt", Category: "S", Rate: 1900}},
		Taxes:      []Tax{{Category: "S", Rate: 1900, Basis: 24300, Amount: 4617}},
		Totals:     Totals{Lines: 27000, Allowances: 2700, Net: 24300, Vat: 4617, Gross: 28917, Payable: 28917},
	}
}

func TestRoundTrip(t *testing.T) {
	want := full()
	received, err := Read(Marshal(want))
	if err != nil {
		t.Fatal(err)
	}
	got := received.Document
	if len(got.Check()) > 0 || got.Syntax != "CII" || got.Guideline != guidelineXRechnung {
		t.Fatalf("%v %s %s", got.Check(), got.Syntax, got.Guideline)
	}
	got.Format, got.Syntax, got.Guideline, got.Attachments = want.Format, "", "", nil
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\ngelesen  %+v\nerwartet %+v", got, want)
	}
}

func TestReadUBL(t *testing.T) {
	for name, kind := range map[string]string{"ubl-rechnung.xml": "380", "ubl-gutschrift.xml": "381"} {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		received, err := Read(raw)
		if err != nil {
			t.Fatal(err)
		}
		d := received.Document
		if warnings := d.Check(); len(warnings) > 0 || d.TypeCode != kind || d.Seller.Name != "Lieferant GmbH" || d.Seller.VatID != "DE123456789" || d.Totals.Gross != 14635 ||
			len(d.Lines) != 2 || d.Lines[0].Quantity != "2.5" || d.Lines[0].UnitPrice != "40.0000" || d.Taxes[1].Rate != 700 || d.Notes[0] != "Danke & bis bald" || !d.Allowances[0].Charge {
			t.Fatalf("%s: %v %+v", name, d.Check(), d)
		}
	}
}

func TestDangerousXMLIsRejected(t *testing.T) {
	valid := string(Marshal(full()))
	body := valid[strings.Index(valid, "<rsm:"):]
	deep := strings.Repeat("<a>", 100) + strings.Repeat("</a>", 100)
	for name, content := range map[string]string{
		"externe Entität":  `<?xml version="1.0"?><!DOCTYPE x [<!ENTITY e SYSTEM "file:///etc/passwd">]>` + strings.Replace(body, "RE-1", "&e;", 1),
		"interne Entität":  `<!DOCTYPE x [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;&a;">]>` + body,
		"fremde DTD":       `<!DOCTYPE x SYSTEM "http://localhost/x.dtd">` + body,
		"unbekannte Entit": strings.Replace(body, "RE-1", "&unbekannt;", 1),
		"zu tief":          deep,
		"zu viele":         "<a>" + strings.Repeat("<b/>", maxXMLNodes+1) + "</a>",
		"zu groß":          "<a>" + strings.Repeat(" ", maxXMLBytes) + "</a>",
		"abgeschnitten":    body[:len(body)/2],
		"andere Datei":     "<html><body/></html>",
		"leer":             "",
		"UTF-7":            `<?xml version="1.0" encoding="UTF-7"?>` + body,
		"falsche Zahl":     strings.Replace(body, ">289.17<", ">1e99<", 1),
		"zu große Zahl":    strings.Replace(body, ">289.17<", ">99999999999999999999<", 1),
		"falsches Datum":   strings.Replace(body, "20260301", "20261341", 1),
		"ohne Nummer":      strings.Replace(body, "RE-1", "", 1),
	} {
		if received, err := Read([]byte(content)); err == nil {
			t.Errorf("%s: angenommen: %+v", name, received.Document)
		} else if strings.Contains(err.Error(), "root:") {
			t.Errorf("%s: Dateiinhalt in der Meldung", name)
		}
	}
}

func TestOtherCharsetsAndControlCharacters(t *testing.T) {
	latin := strings.Replace(string(Marshal(full())), "UTF-8", "ISO-8859-1", 1)
	raw := []byte{}
	for _, char := range latin {
		raw = append(raw, byte(char))
	}
	received, err := Read(raw)
	if err != nil || received.Document.Buyer.City != "Köln" {
		t.Fatalf("%v %+v", err, received)
	}
	hidden := full()
	hidden.Seller.Name = "Muster\u202eHbmG"
	received, err = Read(Marshal(hidden))
	if err != nil || received.Document.Seller.Name != "MusterHbmG" {
		t.Fatalf("Steuerzeichen bleiben stehen: %v", err)
	}
}

func deflate(t *testing.T, content []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zlib.NewWriter(&buffer)
	if _, err := writer.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestReadFromPDF(t *testing.T) {
	stream := func(dictionary string, content []byte) string {
		return fmt.Sprintf("%%PDF-1.7\n1 0 obj\n<<%s/Length %d>>\nstream\n%s\nendstream\nendobj\n", dictionary, len(content), content)
	}
	xml := Marshal(full())
	for name, pdf := range map[string]string{
		"unkomprimiert": stream("/Type/EmbeddedFile", xml), "komprimiert": stream("/Filter/FlateDecode", deflate(t, xml)),
	} {
		received, err := Read([]byte(pdf))
		if err != nil || !received.FromPDF || !bytes.Equal(received.XML, bytes.TrimRight(xml, "\n")) && !bytes.Equal(received.XML, xml) {
			t.Errorf("%s: %v", name, err)
		}
	}
	bomb := deflate(t, make([]byte, 30<<20))
	for name, pdf := range map[string]string{
		"ohne XML": stream("", []byte("BT ET")), "verschlüsselt": stream("/Encrypt 5 0 R", xml), "nur Kopf": "%PDF-1.7",
		"Bombe": strings.Repeat(stream("/Filter/FlateDecode", bomb), 30), "offene Ströme": "%PDF-1.7\n" + strings.Repeat("stream\n", 1<<20),
	} {
		start := time.Now()
		if _, err := Read([]byte(pdf)); err == nil {
			t.Errorf("%s: angenommen", name)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Errorf("%s: dauerte %s", name, elapsed)
		}
	}
}

func TestCheckFindsWrongSums(t *testing.T) {
	d := full()
	d.Totals.Gross, d.Taxes[0].Amount = 1, 9
	if warnings := d.Check(); len(warnings) < 3 {
		t.Fatalf("Abweichungen nicht erkannt: %v", warnings)
	}
}

func TestCodes(t *testing.T) {
	for value, want := range map[string]bool{
		"04011000-1234512345-06": true, "04011000-1234512345-07": false, "04011000": false, "": false, "0401100x-1-06": false,
		"04011000-1234512345-06-1": false, "04011000--06": false,
	} {
		if ValidLeitwegID(value) != want {
			t.Errorf("Leitweg-ID %q: erwartet %v", value, want)
		}
	}
	for value, want := range map[string]bool{"DE02120300000000202051": true, "DE02120300000000202052": false, "GB82WEST12345698765432": true, "DE": false, "": false, "DE02120300000000202051 ": false} {
		if ValidIBAN(value) != want {
			t.Errorf("IBAN %q: erwartet %v", value, want)
		}
	}
	for value, want := range map[string]string{"Stück": "H87", " Stk. ": "H87", "Std.": "HUR", "TAGE": "DAY", "m²": "MTK", "pcs": "H87", "Days": "DAY", "hrs.": "HUR", "Bündel": "", "": ""} {
		if code, ok := UnitCode(value); code != want || ok != (want != "") {
			t.Errorf("Einheit %q: %q", value, code)
		}
	}
	for code := range unitNames {
		if found, ok := UnitCode(UnitName(code)); !ok || found != code {
			t.Errorf("Einheit %s ist nicht umkehrbar", code)
		}
	}
	for value, want := range map[string]string{"de": "DE", "Deutschland": "DE", "österreich": "AT", "Switzerland": "CH", "UK": "GB", "XX": "", "EU": "", "": "", "Atlantis": ""} {
		if got := CountryCode(value); got != want {
			t.Errorf("Land %q: %q statt %q", value, got, want)
		}
	}
	if CountryName("AT") != "Österreich" || !KnownAddressScheme("EM") || KnownAddressScheme("0002 0007") || KnownAddressScheme("") {
		t.Error("Codelisten falsch")
	}
}

func TestDecimals(t *testing.T) {
	for value, want := range map[string]int64{"1.005": 101, "-1.005": -101, "0.004": 0, "12": 1200, "-0.01": -1} {
		if got, err := parseCents(value); err != nil || got != want {
			t.Errorf("%s: %d (%v)", value, got, err)
		}
	}
	if Decimal(-5) != "-0.05" || Decimal(123456) != "1234.56" {
		t.Error("Schreibweise falsch")
	}
}

func TestVatIDs(t *testing.T) {
	for value, want := range map[string]bool{
		"de 123.456.789": true, "GR123456789": true, "ATU12345678": true, "NL123456789B01": true, "CHE-123.456.789 MWST": true, "NO923456789MVA": true,
		"DE12345": false, "HRB 12345": false, "123/456/78901": false, "": false, "USA": false,
	} {
		if got := ValidVatID(NormalizeVatID(value)); got != want {
			t.Errorf("%q: %v", value, got)
		}
	}
	if KnownVatID("NO923456789MVA") {
		t.Error("Aufbau für Norwegen ist nicht hinterlegt")
	}
}
