package application

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Erfundene Testdaten: Leitweg-ID und IBAN sind die amtlichen Beispielwerte.
func sampleIssuer() *domain.Issuer {
	return &domain.Issuer{Name: "Muster Veranstaltungstechnik GmbH", Street: "Musterweg 1", Zip: "12345", City: "Musterstadt", Country: "Deutschland",
		Phone: "+49 30 1234567", Email: "rechnung@example.com", TaxNumber: "12/345/67890", VatID: "DE123456789", TradeRegister: "HRB 1234, Amtsgericht Musterstadt",
		ManagingDirector: "Erika Muster", IBAN: "DE02 1203 0000 0000 2020 51", BIC: "BYLADEM1001", ContactName: "Erika Muster"}
}

func sampleInvoice(change func(*domain.Invoice)) *domain.Invoice {
	inv := &domain.Invoice{InvoiceNumber: "RE-2026-00042", InvoiceType: domain.InvoiceTypeInvoice, Status: domain.StatusDraft,
		CustomerName: "Kunde & Söhne <GmbH>", CustomerEmail: "kunde@example.org", InvoiceDate: "2026-03-01", DueDate: "2026-03-31", PerformanceDate: "2026-02-27",
		VatRate: 1900, Notes: "Vielen Dank für Ihren Auftrag.\nWir freuen uns auf ein Wiedersehen.",
		EInvoiceData: domain.EInvoiceData{CustomerStreet: "Kundenstraße 5", CustomerAddressExtra: "2. Stock", CustomerZip: "54321", CustomerCity: "Köln", CustomerReference: "K-4711", PurchaseOrderNumber: "PO-99"}}
	if change != nil {
		change(inv)
	}
	return inv
}

func position(text, unit string, quantity, price, rate, discount int64) *domain.InvoiceItem {
	return &domain.InvoiceItem{Description: text, Unit: unit, Quantity: domain.Whole(quantity), UnitPrice: price, VatRate: rate, DiscountPct: discount}
}

func standardItems() []*domain.InvoiceItem {
	return []*domain.InvoiceItem{
		position("Lautsprecher PA-12\nmit Stativ", "Stück", 4, 4999, 1900, 0),
		position("Tontechniker", "Stunden", 7, 6550, 1900, 1050),
		position("Programmheft", "Stück", 333, 133, 700, 333),
	}
}

func zeroItems() []*domain.InvoiceItem {
	return []*domain.InvoiceItem{position("Lichtanlage", "Tage", 3, 33333, 0, 0), position("Aufbau", "pauschal", 1, 15050, 0, 1250)}
}

type sample struct {
	name     string
	inv      *domain.Invoice
	items    []*domain.InvoiceItem
	original *domain.Invoice
	category string
	kind     string
}

func reversalOf(kind string, change func(*domain.Invoice)) (*domain.Invoice, *domain.Invoice) {
	original := sampleInvoice(func(i *domain.Invoice) { i.InvoiceType = kind; i.InvoiceNumber = "RE-2026-00041" })
	return sampleInvoice(func(i *domain.Invoice) {
		i.InvoiceType, i.InvoiceNumber, i.DueDate, i.CancellationReason = domain.InvoiceTypeReversal, "ST-2026-00001", "", "Falscher Kunde"
		if change != nil {
			change(i)
		}
	}), original
}

func negated(items []*domain.InvoiceItem) []*domain.InvoiceItem {
	for _, item := range items {
		item.Quantity = item.Quantity.Negated()
	}
	return items
}

func samples() []sample { return append(basicSamples(), finalSamples()...) }

// basicSamples deckt alle Belegarten ohne Abzüge und alle Steuerfälle ab.
func basicSamples() []sample {
	reverse := func(vatID, country string) func(*domain.Invoice) {
		return func(i *domain.Invoice) {
			i.IsReverseCharge, i.CustomerVatID, i.CustomerCountry = true, vatID, country
		}
	}
	exempt := func(category, reason, vatID, country string) func(*domain.Invoice) {
		return func(i *domain.Invoice) {
			i.TaxExemptionCategory, i.TaxExemptionReason, i.CustomerVatID, i.CustomerCountry = category, reason, vatID, country
		}
	}
	kind := func(kind string) func(*domain.Invoice) { return func(i *domain.Invoice) { i.InvoiceType = kind } }
	reversal, original := reversalOf(domain.InvoiceTypeInvoice, func(i *domain.Invoice) { i.DiscountPct = 750 })
	creditReversal, credit := reversalOf(domain.InvoiceTypeCreditNote, nil)
	smallReversal, smallOriginal := reversalOf(domain.InvoiceTypeInvoice, func(i *domain.Invoice) { i.Kleinunternehmer = true })
	return []sample{
		{"rechnung", sampleInvoice(nil), standardItems(), nil, "S", "380"},
		{"rabatt-behoerde", sampleInvoice(func(i *domain.Invoice) { i.DiscountPct, i.LeitwegID = 333, "04011000-1234512345-06" }), standardItems(), nil, "S", "380"},
		{"teilrechnung", sampleInvoice(kind(domain.InvoiceTypePartial)), standardItems(), nil, "S", "326"},
		{"abschlag", sampleInvoice(kind(domain.InvoiceTypeAdvance)), standardItems(), nil, "S", ""},
		{"gutschrift", sampleInvoice(kind(domain.InvoiceTypeCreditNote)), standardItems(), nil, "S", "381"},
		{"storno", reversal, negated(standardItems()), original, "S", "384"},
		{"storno-gutschrift", creditReversal, negated(standardItems()), credit, "S", "381"},
		{"storno-kleinunternehmer", smallReversal, negated(zeroItems()), smallOriginal, "E", "384"},
		{"kleinunternehmer", sampleInvoice(func(i *domain.Invoice) { i.Kleinunternehmer = true }), zeroItems(), nil, "E", "380"},
		{"rc-inland", sampleInvoice(reverse("DE 987 654 321", "DE")), zeroItems(), nil, "AE", "380"},
		{"rc-eu", sampleInvoice(reverse("ATU12345678", "AT")), zeroItems(), nil, "AE", "380"},
		{"rc-drittland", sampleInvoice(reverse("", "US")), zeroItems(), nil, "O", "380"},
		{"rc-schweiz-rabatt", sampleInvoice(func(i *domain.Invoice) { reverse("CHE-123.456.788 MWST", "CH")(i); i.DiscountPct = 1000 }), zeroItems(), nil, "O", "380"},
		{"steuerfrei", sampleInvoice(exempt("E", "Steuerfrei nach § 4 Nr. 20 Buchst. a UStG.", "", "DE")), zeroItems(), nil, "E", "380"},
		{"ausfuhr", sampleInvoice(exempt("G", "", "", "CH")), zeroItems(), nil, "G", "380"},
		{"ig-lieferung", sampleInvoice(exempt("K", "", "FR12345678901", "FR")), zeroItems(), nil, "K", "380"},
		{"nullsatz-gemischt", sampleInvoice(exempt("Z", "", "", "DE")), append(standardItems(), zeroItems()...), nil, "Z", "380"},
		{"bar", sampleInvoice(func(i *domain.Invoice) { i.PaymentMeansCode = "10" }), standardItems(), nil, "S", "380"},
	}
}

// TestEInvoiceSamples erzeugt alle Fälle in beiden Formaten und liest sie zurück.
// Mit EINVOICE_SAMPLE_DIR werden sie zusätzlich für den KoSIT-Validator und
// veraPDF abgelegt.
func TestEInvoiceSamples(t *testing.T) {
	directory := os.Getenv("EINVOICE_SAMPLE_DIR")
	for _, format := range []string{einvoice.FormatXRechnung, einvoice.FormatZUGFeRD} {
		for _, tt := range samples() {
			t.Run(format+"/"+tt.name, func(t *testing.T) {
				inv, issuer := tt.inv, sampleIssuer()
				inv.EInvoiceFormat = format
				if err := errors.Join(validateInvoice(inv), applyInvoiceTotals(inv, tt.items)); err != nil {
					t.Fatal(err)
				}
				inv.TaxNote = inv.TaxNoteFor(domain.InvoiceVatGroups(inv, tt.items))
				xml, err := createEInvoice(inv, tt.items, issuer, tt.original)
				if err != nil {
					t.Fatal(err)
				}
				finalized := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
				inv.Status, inv.FinalizedAt = domain.StatusFinalized, &finalized
				content, extension := xml, ".xml"
				if format == einvoice.FormatZUGFeRD {
					if content, err = renderArchive(InvoicePDFData{Invoice: inv, Items: tt.items, Company: *issuer}, xml); err != nil {
						t.Fatal(err)
					}
					extension = ".pdf"
				}
				if directory != "" {
					for ending, data := range map[string][]byte{".xml": xml, extension: content} {
						if err := os.WriteFile(filepath.Join(directory, format+"-"+tt.name+ending), data, 0o600); err != nil {
							t.Fatal(err)
						}
					}
				}
				received, err := einvoice.Read(content)
				if err != nil {
					t.Fatal(err)
				}
				document := received.Document
				if warnings := document.Check(); len(warnings) > 0 {
					t.Fatalf("Summen: %v", warnings)
				}
				if document.Totals.Gross != inv.TotalGross || document.Number != inv.InvoiceNumber || document.Buyer.Name != inv.CustomerName {
					t.Fatalf("gelesen: %+v", document)
				}
				if last := document.Taxes[len(document.Taxes)-1]; last.Category != tt.category {
					t.Fatalf("Steuerkategorie %s statt %s", last.Category, tt.category)
				}
				if tt.kind != "" && document.TypeCode != tt.kind {
					t.Fatalf("Belegart %s statt %s", document.TypeCode, tt.kind)
				}
			})
		}
	}
}

// Kontenlogik (DATEV) und Steuerkategorie müssen aus derselben Einordnung stammen.
func TestReverseChargeMatchesAccounts(t *testing.T) {
	for _, tt := range []struct {
		vatID, country string
		account        int64
		category, note string
	}{
		{"DE123456789", "AT", 8337, "AE", domain.NoteReverseCharge},
		{"ATU12345678", "", 8336, "AE", domain.NoteReverseCharge},
		{"GR123456789", "GR", 8336, "AE", domain.NoteReverseCharge},
		{"XI123456789", "GB", 8338, "O", domain.NoteThirdCountry},
		{"", "US", 8338, "O", domain.NoteThirdCountry},
		{"", "GR", 8336, "AE", domain.NoteReverseCharge},
		{"", "", 8337, "AE", domain.NoteReverseCharge},
	} {
		inv := &domain.Invoice{IsReverseCharge: true, CustomerVatID: tt.vatID}
		inv.CustomerCountry = tt.country
		if account, treatment := revenueFor(inv, 0, domain.ChartSKR03).account, inv.Treatment(0); account != tt.account || treatment.Category != tt.category || treatment.Note != tt.note {
			t.Errorf("%q/%q: Konto %d, Kategorie %s, Hinweis %q", tt.vatID, tt.country, account, treatment.Category, treatment.Note)
		}
	}
}

func TestMissingDataIsNamedTogether(t *testing.T) {
	inv := sampleInvoice(func(i *domain.Invoice) {
		i.EInvoiceFormat, i.CustomerStreet, i.CustomerAddressExtra, i.CustomerReference, i.CustomerEmail = einvoice.FormatXRechnung, "", "", "", ""
	})
	items := []*domain.InvoiceItem{position("Kabel", "Bündel", 1, 1000, 0, 0)}
	issuer := &domain.Issuer{Name: "Muster", Street: "Weg 1", Zip: "12345", City: "Ort", TaxNumber: "1/2/3"}
	if err := validateInvoice(inv); err != nil {
		t.Fatal(err)
	}
	_, err := createEInvoice(inv, items, issuer, nil)
	if err == nil {
		t.Fatal("Fehler erwartet")
	}
	for _, part := range []string{"Leitweg-ID oder Kundenreferenz", "„Bündel“ in Position 1", "Grund für Positionen mit 0 %", "Land der eigenen Firma", "Ansprechpartner", "Telefonnummer",
		"E-Mail-Adresse der eigenen Firma", "Anschrift des Kunden", "E-Mail-Adresse des Kunden", "IBAN"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%q fehlt in: %v", part, err)
		}
	}
}

func TestSplitAndComposeAddress(t *testing.T) {
	for _, tt := range []struct{ text, street, extra, zip, city, country string }{
		{"Musterweg 1\n12345 Musterstadt", "Musterweg 1", "", "12345", "Musterstadt", "DE"},
		{"Abt. Technik\r\nMusterweg 1\r\n12345 Bad Ort\r\nDeutschland", "Musterweg 1", "Abt. Technik", "12345", "Bad Ort", "DE"},
		{"Ring 2\n1010 Wien\nÖsterreich", "Ring 2", "", "1010", "Wien", "AT"},
		{"Ring 2\n1010 Wien", "", "", "", "", ""},
		{"Musterweg 1, 12345 Musterstadt", "", "", "", "", ""},
	} {
		inv := &domain.Invoice{CustomerAddress: tt.text}
		inv.SplitAddress()
		if got := inv.EInvoiceData; got.CustomerStreet != tt.street || got.CustomerAddressExtra != tt.extra || got.CustomerZip != tt.zip || got.CustomerCity != tt.city || got.CustomerCountry != tt.country {
			t.Errorf("%q: %+v", tt.text, got)
		}
	}
	inv := &domain.Invoice{EInvoiceData: domain.EInvoiceData{CustomerStreet: "Ring 2", CustomerZip: "1010", CustomerCity: "Wien", CustomerCountry: "AT"}}
	if inv.ComposeAddress(); inv.CustomerAddress != "Ring 2\n1010 Wien\nÖsterreich" {
		t.Errorf("Anschrift: %q", inv.CustomerAddress)
	}
}

// Mehrere Seiten und Zeichen ohne Schriftbild dürfen PDF/A nicht verletzen; das
// gespeicherte XML steckt unverändert in der Datei.
func TestArchiveKeepsStoredXML(t *testing.T) {
	finalized := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	inv := sampleInvoice(func(i *domain.Invoice) {
		i.EInvoiceFormat, i.Status, i.FinalizedAt = einvoice.FormatZUGFeRD, domain.StatusFinalized, &finalized
		i.Notes = "Zeichen: Łódź, 日本, \U0001F600, Привет"
	})
	items := []*domain.InvoiceItem{}
	for range 60 {
		items = append(items, position(strings.Repeat("Traverse mit sehr langer Beschreibung ", 5), "Stück", 1, 100, 1900, 0))
	}
	if err := errors.Join(validateInvoice(inv), applyInvoiceTotals(inv, items)); err != nil {
		t.Fatal(err)
	}
	xml, err := createEInvoice(inv, items, sampleIssuer(), nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := renderArchive(InvoicePDFData{Invoice: inv, Items: items, Company: *sampleIssuer()}, xml)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, xml) || bytes.Count(raw, []byte("/Type /Page\n")) < 3 {
		t.Fatalf("XML oder Seiten fehlen (%d Seiten)", bytes.Count(raw, []byte("/Type /Page\n")))
	}
	if directory := os.Getenv("EINVOICE_SAMPLE_DIR"); directory != "" {
		if err := os.WriteFile(filepath.Join(directory, "zugferd-mehrseitig.pdf"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInvalidEInvoiceInput(t *testing.T) {
	for name, change := range map[string]func(*domain.EInvoiceData){
		"Format":      func(d *domain.EInvoiceData) { d.EInvoiceFormat = "edifact" },
		"Leitweg-ID":  func(d *domain.EInvoiceData) { d.LeitwegID = "04011000-1234512345-07" },
		"Land":        func(d *domain.EInvoiceData) { d.CustomerCountry = "Atlantis" },
		"Zahlungsart": func(d *domain.EInvoiceData) { d.PaymentMeansCode = "59" },
		"Kategorie":   func(d *domain.EInvoiceData) { d.TaxExemptionCategory = "S" },
		"Kennung": func(d *domain.EInvoiceData) {
			d.CustomerElectronicAddress, d.CustomerElectronicAddressScheme = "1", "ZZ"
		},
		"E-Mail als Kanal": func(d *domain.EInvoiceData) {
			d.CustomerElectronicAddress, d.CustomerElectronicAddressScheme = "x", "EM"
		},
		"Zu langer Zusatz":  func(d *domain.EInvoiceData) { d.CustomerAddressExtra = strings.Repeat("x", 201) },
		"Kennung vergessen": func(d *domain.EInvoiceData) { d.CustomerElectronicAddress = "991-1234" },
	} {
		inv := sampleInvoice(func(i *domain.Invoice) { change(&i.EInvoiceData) })
		if normalizeEInvoice(inv) == nil {
			t.Errorf("%s: Fehler erwartet", name)
		}
	}
}
