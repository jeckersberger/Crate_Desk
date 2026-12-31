package domain

import (
	"encoding/json"
	"testing"
)

func TestQuantityText(t *testing.T) {
	for raw, want := range map[string][2]string{
		"0": {"0", "0"}, "3": {"3", "3"}, "-3": {"-3", "-3"}, "100000": {"100000", "100000"},
		"2.5": {"2.5", "2,5"}, "2.500": {"2.5", "2,5"}, "3.000": {"3", "3"}, "0.001": {"0.001", "0,001"},
		"-0.25": {"-0.25", "-0,25"}, "-12.05": {"-12.05", "-12,05"}, "1.0500000": {"1.05", "1,05"},
	} {
		quantity, err := ParseQuantity(raw)
		if err != nil || quantity.String() != want[0] || quantity.German() != want[1] {
			t.Errorf("%s ergab %s und %s (%v)", raw, quantity, quantity.German(), err)
		}
	}
	for _, raw := range []string{"", "-", ".5", "1,5", "1.2345", "1e3", "x", "1.2.3", "--1", " 1", "99999999999999999", `"2"`} {
		if quantity, err := ParseQuantity(raw); err == nil {
			t.Errorf("%q wurde als %s gelesen", raw, quantity)
		}
	}
}

func TestQuantityJSON(t *testing.T) {
	// Ganze Mengen bleiben in der Schnittstelle einfache Zahlen.
	item := InvoiceItem{Quantity: Whole(3)}
	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil || wire["quantity"] != float64(3) {
		t.Fatalf("%s %v", raw, err)
	}
	for raw, want := range map[string]int64{`{"quantity":2.5}`: 2500, `{"quantity":7}`: 7000, `{"quantity":null}`: 0, `{}`: 0} {
		var read InvoiceItem
		if err := json.Unmarshal([]byte(raw), &read); err != nil || read.Quantity.Thousandths() != want {
			t.Errorf("%s ergab %d (%v)", raw, read.Quantity.Thousandths(), err)
		}
	}
	if err := json.Unmarshal([]byte(`{"quantity":0.0001}`), &item); err == nil {
		t.Error("vier Nachkommastellen wurden still gerundet")
	}
}

func TestLineNetRoundsOnceHalfUp(t *testing.T) {
	quantity := func(raw string) Quantity {
		value, err := ParseQuantity(raw)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, tt := range []struct {
		quantity              string
		price, discount, want int64
	}{
		{"2.5", 6550, 0, 16375}, {"0.5", 1, 0, 1}, {"0.499", 1, 0, 0}, {"-0.5", 1, 0, -1},
		{"0.333", 1000, 0, 333}, {"1.5", 333, 0, 500}, // 499,5
		{"2.5", 333, 1000, 749},                           // 749,25; zweimal gerundet wären es 750
		{"100000", 1_000_000_000, 0, 100_000_000_000_000}, // größte erlaubte Position
		{"3", 333, 10000, 0},
	} {
		if got := (Line{Quantity: quantity(tt.quantity), UnitPrice: tt.price, DiscountPct: tt.discount}).LineNet(); got != tt.want {
			t.Errorf("%s x %d - %d ergab %d statt %d", tt.quantity, tt.price, tt.discount, got, tt.want)
		}
	}
	// Ganze Mengen rechnen wie vor der Umstellung, positiv wie negativ.
	for units := int64(-7); units <= 7; units++ {
		for price := int64(0); price < 500; price += 7 {
			for discount := int64(0); discount <= BasisPoints; discount += 777 {
				if got, want := (Line{Quantity: Whole(units), UnitPrice: price, DiscountPct: discount}).LineNet(), roundDiv(units*price*(BasisPoints-discount), BasisPoints); got != want {
					t.Fatalf("%d x %d - %d ergab %d statt %d", units, price, discount, got, want)
				}
			}
		}
	}
}
