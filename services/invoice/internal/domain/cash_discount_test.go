package domain

import (
	"math"
	"testing"
)

func discounted(gross int64) *Invoice {
	return &Invoice{InvoiceType: InvoiceTypeInvoice, Status: StatusSent, InvoiceDate: "2026-12-20", TotalGross: gross, CashDiscount: CashDiscount{CashDiscountPct: 200, CashDiscountDays: 14}}
}

func TestCashDiscountAmount(t *testing.T) {
	inv := discounted(119_00)
	if inv.CashDiscountAmount() != 238 || inv.CashDiscountUntil() != "2027-01-03" {
		t.Fatalf("Skonto %d bis %s", inv.CashDiscountAmount(), inv.CashDiscountUntil())
	}
	inv.AmountCredited = 19_00
	if inv.CashDiscountAmount() != 200 || inv.CashDiscountOffered() != 238 {
		t.Fatalf("nach Gutschrift %d, laut Beleg %d", inv.CashDiscountAmount(), inv.CashDiscountOffered())
	}
	inv.AmountPaid, inv.AmountDiscounted = 98_00, 200
	if inv.CashDiscountAmount() != 0 || inv.Remaining() != 0 {
		t.Fatalf("zweites Skonto %d, offen %d", inv.CashDiscountAmount(), inv.Remaining())
	}
	for name, change := range map[string]func(*Invoice){
		"Proforma":      func(i *Invoice) { i.InvoiceType = InvoiceTypeProforma },
		"Gutschrift":    func(i *Invoice) { i.InvoiceType = InvoiceTypeCreditNote },
		"ohne Frist":    func(i *Invoice) { i.CashDiscountDays = 0 },
		"nichts zu tun": func(i *Invoice) { i.TotalGross = 0 },
	} {
		inv := discounted(10_00)
		if change(inv); inv.CashDiscountAmount() != 0 || inv.CashDiscountOffered() != 0 {
			t.Errorf("%s bietet Skonto an", name)
		}
	}
}

func TestDiscountGroupsAddUp(t *testing.T) {
	groups := []VatGroup{{Rate: 1900, Net: 100_00, Vat: 19_00}, {Rate: 700, Net: 33_33, Vat: 2_33}, {Rate: 0, Net: 1, Vat: 0}}
	for _, amount := range []int64{1, 2, 7, 309, 3093} {
		parts, reversed, sum := DiscountGroups(amount, groups), DiscountGroups(-amount, groups), int64(0)
		for i, part := range parts {
			sum += part.Net + part.Vat
			if reversed[i].Net != -part.Net || reversed[i].Vat != -part.Vat {
				t.Fatalf("%d: Rücknahme %+v zu %+v", amount, reversed[i], part)
			}
		}
		if sum != amount {
			t.Fatalf("%d ergibt %d", amount, sum)
		}
	}
	single := DiscountGroups(238, []VatGroup{{Rate: 1900, Net: 100_00, Vat: 19_00}})
	if len(single) != 1 || single[0].Net != 200 || single[0].Vat != 38 || SumVat(single) != 38 {
		t.Fatalf("%+v", single)
	}
	if DiscountGroups(0, groups) != nil || DiscountGroups(5, nil) != nil {
		t.Fatal("ohne Betrag oder Rechnung gibt es nichts zu verteilen")
	}
}

func TestMulDivRoundsAndDoesNotOverflow(t *testing.T) {
	for _, tt := range [][4]int64{{5, 1, 2, 3}, {-5, 1, 2, -3}, {1, 1, 3, 0}, {math.MaxInt64, 1000, 1000, math.MaxInt64}} {
		if got := mulDiv(tt[0], tt[1], tt[2]); got != tt[3] {
			t.Errorf("mulDiv(%d,%d,%d) = %d", tt[0], tt[1], tt[2], got)
		}
	}
}
