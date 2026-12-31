package domain

import (
	"testing"

	"github.com/google/uuid"
)

func TestShopPositionsShareTheStock(t *testing.T) {
	lamp, cable, spare := uuid.New(), uuid.New(), uuid.New()
	device := ShopNeed{Parts: []ShopPart{{EquipmentID: lamp, PerPiece: 1}, {EquipmentID: cable, PerPiece: 2, Included: true}}}
	set := ShopNeed{Types: []ShopTypePart{{Name: "Lampe", PerPiece: 2, Candidates: []ShopPart{{EquipmentID: lamp}, {EquipmentID: spare}}}}}

	free := map[uuid.UUID]int64{lamp: 5, cable: 7, spare: 1}
	if got := device.Take(free, 4); got != 3 { // the cable is short
		t.Fatalf("device %d", got)
	}
	if got := set.Take(free, 9); got != 1 || free[lamp] != 0 || free[spare] != 1 || free[cable] != 1 {
		t.Fatalf("set %d %v", got, free)
	}
	if got := (ShopNeed{}).Take(free, 1); got != 0 {
		t.Fatalf("a set without content is not available: %d", got)
	}
	if got := device.Take(map[uuid.UUID]int64{lamp: -2, cable: 9}, 1); got != 0 {
		t.Fatalf("negative stock: %d", got)
	}
}

func TestShopAllocationNamesWhatIsMissing(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	set := ShopNeed{Types: []ShopTypePart{{Name: "Box", PerPiece: 2, Candidates: []ShopPart{{EquipmentID: a, Name: "Box A"}, {EquipmentID: b, Name: "Box B"}}}}}
	allocations, missing := set.Allocate(map[uuid.UUID]int64{a: 1, b: 2}, 2)
	if len(allocations) != 2 || allocations[0].Quantity != 1 || allocations[1].Quantity != 2 || !allocations[0].Included || len(missing) != 1 || missing[0].Quantity != 1 {
		t.Fatalf("%+v %+v", allocations, missing)
	}
	device := ShopNeed{Parts: []ShopPart{{EquipmentID: a, PerPiece: 1}, {EquipmentID: b, PerPiece: 3, Included: true}}}
	allocations, missing = device.Allocate(map[uuid.UUID]int64{}, 2)
	if len(allocations) != 2 || allocations[0].Quantity != 2 || allocations[0].Included || allocations[1].Quantity != 6 || len(missing) != 0 {
		t.Fatalf("the project shows the shortage: %+v %+v", allocations, missing)
	}
}
