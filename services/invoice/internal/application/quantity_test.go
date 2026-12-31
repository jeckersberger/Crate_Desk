package application

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// wholeQuantityDigest wurde vor der Einführung von Dezimalmengen erzeugt. Prüfwert
// und XML von Rechnungen mit ganzen Mengen dürfen sich nie ändern.
const wholeQuantityDigest = "a250dab22dce0dbeed82cfdabcfe1a230c83a3abb2d363d7a9fced5709eca048"

func TestWholeQuantitiesStayByteIdentical(t *testing.T) {
	digest := sha256.New()
	for i, tt := range basicSamples() {
		for n, item := range tt.items {
			item.ID = uuid.NewSHA1(uuid.Nil, []byte(fmt.Sprint(i, "/", n)))
		}
		tt.inv.EInvoiceFormat = einvoice.FormatXRechnung
		if err := errors.Join(validateInvoice(tt.inv), applyInvoiceTotals(tt.inv, tt.items)); err != nil {
			t.Fatal(err)
		}
		xml, err := createEInvoice(tt.inv, tt.items, sampleIssuer(), tt.original)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(digest, chainHash(tt.inv, tt.items))
		digest.Write(xml)
	}
	if got := fmt.Sprintf("%x", digest.Sum(nil)); got != wholeQuantityDigest {
		t.Fatalf("Prüfwert oder XML hat sich geändert: %s", got)
	}
}

func decimalItems(t *testing.T) []*domain.InvoiceItem {
	t.Helper()
	items := []*domain.InvoiceItem{
		position("Tontechnikerin", "Stunden", 0, 6550, 1900, 0),
		position("Traverse", "Meter", 0, 3333, 1900, 1050),
		position("Traverse kurz", "Meter", 0, 1, 700, 0),
	}
	for i, raw := range []string{"2.5", "7.333", "0.5"} {
		quantity, err := domain.ParseQuantity(raw)
		if err != nil {
			t.Fatal(err)
		}
		items[i].Quantity = quantity
	}
	return items
}

func TestDecimalQuantitiesInEInvoice(t *testing.T) {
	for _, items := range [][]*domain.InvoiceItem{decimalItems(t), negated(decimalItems(t))} {
		inv := sampleInvoice(func(i *domain.Invoice) { i.EInvoiceFormat, i.DiscountPct = einvoice.FormatXRechnung, 333 })
		var original *domain.Invoice
		if items[0].Quantity.Thousandths() < 0 {
			inv, original = reversalOf(domain.InvoiceTypeInvoice, func(i *domain.Invoice) { i.EInvoiceFormat, i.DiscountPct = einvoice.FormatXRechnung, 333 })
		}
		if err := errors.Join(validateInvoice(inv), applyInvoiceTotals(inv, items)); err != nil {
			t.Fatal(err)
		}
		xml, err := createEInvoice(inv, items, sampleIssuer(), original)
		if err != nil {
			t.Fatal(err)
		}
		received, err := einvoice.Read(xml)
		if err != nil {
			t.Fatal(err)
		}
		if warnings := received.Document.Check(); len(warnings) > 0 {
			t.Fatalf("Summen: %v", warnings)
		}
		for i, line := range received.Document.Lines {
			if line.Quantity != items[i].Quantity.String() {
				t.Fatalf("Menge %s statt %s", line.Quantity, items[i].Quantity)
			}
			// EN 16931: Menge x Einzelpreis abzüglich Rabatt ergibt den Positionsbetrag.
			var allowance int64
			for _, entry := range line.Allowances {
				allowance += entry.Amount
			}
			if base := (domain.Line{Quantity: items[i].Quantity, UnitPrice: items[i].UnitPrice}).LineNet(); base-allowance != line.Net {
				t.Fatalf("Position %d: %d - %d ist nicht %d", i+1, base, allowance, line.Net)
			}
		}
	}
	// 2,5 x 65,50 = 163,75; 7,333 x 33,33 = 244,41 abzüglich 10,5 % = 218,75; 0,5 x 0,01 = 0,01
	inv := sampleInvoice(nil)
	if err := applyInvoiceTotals(inv, decimalItems(t)); err != nil {
		t.Fatal(err)
	}
	if inv.TotalNet != 16375+21875+1 {
		t.Fatalf("Netto %d", inv.TotalNet)
	}
}

func TestDecimalQuantityLimits(t *testing.T) {
	for thousandths, valid := range map[int64]bool{-1: false, 0: false, 1: true, 2500: true, 100_000_000: true, 100_000_001: false} {
		request := ItemRequest{Description: "x", Quantity: domain.QuantityFromThousandths(thousandths), UnitPrice: 1}
		if _, err := request.normalize(1, 1900, false); (err == nil) != valid {
			t.Errorf("%d Tausendstel: %v", thousandths, err)
		}
	}
}

func TestDecimalQuantityInPDF(t *testing.T) {
	inv := sampleInvoice(nil)
	items := decimalItems(t)
	if err := applyInvoiceTotals(inv, items); err != nil {
		t.Fatal(err)
	}
	pdf := newDocument(*sampleIssuer())
	pdf.SetCompression(false)
	pdf.table([]pdfLine{{items[0].Description, items[0].Unit, items[0].Quantity, items[0].UnitPrice, 0, 1900, 16375}})
	var buffer bytes.Buffer
	if err := pdf.Output(&buffer); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buffer.String(), "(2,5)") {
		t.Fatal("die Menge steht nicht mit Komma im PDF")
	}
}
