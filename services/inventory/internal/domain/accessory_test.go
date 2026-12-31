package domain

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
)

func TestOfferAccessoriesAddsUpAllLevels(t *testing.T) {
	ids := map[string]uuid.UUID{}
	id := func(name string) uuid.UUID {
		if _, known := ids[name]; !known {
			ids[name] = uuid.New()
		}
		return ids[name]
	}
	link := func(owner, name string, quantity int, required, active bool) AccessoryLink {
		return AccessoryLink{Owner: id(owner), Accessory: Accessory{EquipmentID: id(name), Name: name, Quantity: quantity, Required: required, IsActive: active}}
	}
	got := OfferAccessories(id("Pult"), []AccessoryLink{
		link("Pult", "Case", 1, true, true),
		link("Pult", "Netzteil", 2, true, true),
		link("Netzteil", "Kabel", 3, true, true),
		link("Case", "Kabel", 1, true, true),
		link("Case", "Deckel", 1, true, true),
		link("Pult", "Lampe", 1, false, true),
		link("Lampe", "Kabel", 5, true, true),
		link("Lampe", "Birne", 2, true, true),
		link("Netzteil", "Adapter", 4, false, true),
		link("Pult", "Alt", 1, true, false),
		link("Alt", "Rest", 1, true, true),
	})
	text := ""
	for _, a := range got {
		text += fmt.Sprintf("%s %d %v; ", a.Name, a.Quantity, a.Required)
	}
	// Kabel: 2 x 3 with the power supplies plus 1 in the case; the five of the
	// merely suggested lamp do not make it mandatory cargo.
	if want := "Case 1 true; Deckel 1 true; Kabel 7 true; Netzteil 2 true; Adapter 8 false; Birne 2 false; Lampe 1 false; "; text != want {
		t.Fatalf("got  %s\nwant %s", text, want)
	}
	if got := OfferAccessories(uuid.New(), nil); got == nil || len(got) != 0 {
		t.Fatalf("empty offer is %v", got)
	}
}

// Every level is reachable over two ways, which would be 2^60 separate paths.
func TestOfferAccessoriesStaysSmallForNestedLinks(t *testing.T) {
	root := uuid.New()
	owner, links := root, []AccessoryLink{}
	for range 60 {
		left, right, next := uuid.New(), uuid.New(), uuid.New()
		for _, pair := range [][2]uuid.UUID{{owner, left}, {owner, right}, {left, next}, {right, next}} {
			links = append(links, AccessoryLink{Owner: pair[0], Accessory: Accessory{EquipmentID: pair[1], Quantity: MaxAccessoryQuantity, Required: true, IsActive: true}})
		}
		owner = next
	}
	got := OfferAccessories(root, links)
	if len(got) != 180 {
		t.Fatalf("%d items", len(got))
	}
	for _, a := range got {
		if a.Quantity < 1 || a.Quantity > maxOfferedQuantity {
			t.Fatalf("quantity %d", a.Quantity)
		}
	}
}
