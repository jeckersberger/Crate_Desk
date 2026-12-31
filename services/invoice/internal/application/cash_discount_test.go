package application

import (
	"strings"
	"testing"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func withDiscount(inv *domain.Invoice) {
	inv.CashDiscount = domain.CashDiscount{CashDiscountPct: 250, CashDiscountDays: 10}
}

func TestCashDiscountTermsInEInvoice(t *testing.T) {
	for _, format := range []string{einvoice.FormatXRechnung, einvoice.FormatZUGFeRD} {
		inv, items := sampleInvoice(withDiscount), standardItems()
		inv.EInvoiceFormat = format
		if err := validateInvoice(inv); err != nil {
			t.Fatal(err)
		}
		if err := applyInvoiceTotals(inv, items); err != nil {
			t.Fatal(err)
		}
		raw, err := createEInvoice(inv, items, sampleIssuer(), nil)
		if err != nil {
			t.Fatal(err)
		}
		// BR-DE-18: eigene Zeile, danach ein Zeilenumbruch vor dem Ende des Elements.
		line := "#SKONTO#TAGE=10#PROZENT=2.50#\n</ram:Description>"
		if got := strings.Contains(string(raw), "&#xA;"+line); got != (format == einvoice.FormatXRechnung) {
			t.Fatalf("%s: Skontozeile vorhanden: %v\n%s", format, got, raw)
		}
		if !strings.Contains(string(raw), "Bei Zahlung bis 11.03.2026 gewähren wir 2,5 % Skonto") {
			t.Fatalf("%s: Skonto fehlt im Klartext", format)
		}
	}
}

func TestCashDiscountIsValidated(t *testing.T) {
	for name, change := range map[string]func(*domain.Invoice){
		"nur Satz":             func(i *domain.Invoice) { i.CashDiscountDays = 0 },
		"nur Frist":            func(i *domain.Invoice) { i.CashDiscountPct = 0 },
		"Satz zu hoch":         func(i *domain.Invoice) { i.CashDiscountPct = 2001 },
		"negativ":              func(i *domain.Invoice) { i.CashDiscountPct = -100 },
		"länger als das Ziel":  func(i *domain.Invoice) { i.CashDiscountDays = 31 },
		"auf einer Gutschrift": func(i *domain.Invoice) { i.InvoiceType = domain.InvoiceTypeCreditNote },
	} {
		inv := sampleInvoice(withDiscount)
		if change(inv); validateInvoice(inv) == nil {
			t.Errorf("%s wurde angenommen", name)
		}
	}
	if err := validateInvoice(sampleInvoice(withDiscount)); err != nil {
		t.Fatal(err)
	}
}

func TestCashDiscountChangesChainHashOnlyWhenAgreed(t *testing.T) {
	plain, agreed := sampleInvoice(nil), sampleInvoice(withDiscount)
	if chainHash(plain, nil) == chainHash(agreed, nil) {
		t.Fatal("Skonto ist nicht im Prüfwert")
	}
}

// Skonto ist Pflichtangabe und steht auch ohne Zahlungsbedingungen und mit eigenem Text da.
func TestCashDiscountIsAlwaysPrinted(t *testing.T) {
	inv, items := sampleInvoice(withDiscount), standardItems()
	if err := applyInvoiceTotals(inv, items); err != nil {
		t.Fatal(err)
	}
	s := invoiceSheet(InvoicePDFData{Invoice: inv, Items: items, Company: *sampleIssuer()})
	if !strings.HasPrefix(s.discount, "Bei Zahlung bis 11.03.2026 gewähren wir 2,5 % Skonto: Abzug ") {
		t.Fatalf("Hinweis: %q", s.discount)
	}
	inv.Language = "en"
	if s := invoiceSheet(InvoicePDFData{Invoice: inv, Items: items, Company: *sampleIssuer()}); !strings.HasPrefix(s.discount, "If paid by ") {
		t.Fatalf("englischer Hinweis: %q", s.discount)
	}
	inv.AmountPaid, inv.AmountDiscounted, inv.AmountCredited = 100, 50, 25
	if after := invoiceSheet(InvoicePDFData{Invoice: inv, Items: items, Company: *sampleIssuer()}); !strings.Contains(after.discount, "If paid by ") {
		t.Fatal("der Beleg ändert sich nach der Zahlung")
	}
}

func TestDiscountFor(t *testing.T) {
	plain := func(*domain.Invoice) {}
	for _, tt := range []struct {
		name         string
		rate         int64
		change       func(*domain.Invoice)
		skr03, skr04 int64
		review       bool
	}{
		{"19 Prozent", 1900, plain, 8736, 4736, false},
		{"7 Prozent", 700, plain, 8731, 4731, false},
		{"0 Prozent", 0, plain, 8700, 4700, true},
		{"Kleinunternehmer", 0, func(i *domain.Invoice) { i.Kleinunternehmer = true }, 8700, 4700, false},
		{"Inland § 13b", 0, func(i *domain.Invoice) {
			i.IsReverseCharge, i.CustomerVatID, i.CustomerCountry = true, "DE123456789", "DE"
		}, 8741, 4741, false},
		{"EU", 0, func(i *domain.Invoice) {
			i.IsReverseCharge, i.CustomerVatID, i.CustomerCountry = true, "ATU12345678", "AT"
		}, 8742, 4742, false},
		{"Drittland", 0, func(i *domain.Invoice) { i.IsReverseCharge, i.CustomerCountry = true, "CH" }, 8700, 4700, false},
	} {
		inv := sampleInvoice(tt.change)
		for chart, account := range map[string]int64{domain.ChartSKR03: tt.skr03, domain.ChartSKR04: tt.skr04} {
			if got := discountFor(inv, tt.rate, chart); got.account != account || got.review != tt.review {
				t.Errorf("%s %s: %+v", tt.name, chart, got)
			}
		}
	}
}
