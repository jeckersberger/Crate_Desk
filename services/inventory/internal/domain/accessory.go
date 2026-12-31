package domain

import (
	"cmp"
	"slices"

	"github.com/google/uuid"
)

const (
	// MaxAccessories limits the accessories entered directly at one item.
	MaxAccessories = 50
	// MaxAccessoryQuantity is the largest quantity per item.
	MaxAccessoryQuantity = 1000
	// maxOfferedQuantity stops nested quantities from growing without end.
	maxOfferedQuantity = 1_000_000
)

// Accessory is another item that goes along with an item.
type Accessory struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Name        string    `json:"name"`
	SKU         string    `json:"sku"`
	Kind        string    `json:"kind"`
	Unit        string    `json:"unit"`
	IsActive    bool      `json:"is_active"`
	Quantity    int       `json:"quantity"`
	// Required accessories always go along, the others are suggestions.
	Required bool `json:"required"`
}

// AccessoryLink is an accessory together with the item it belongs to.
type AccessoryLink struct {
	Owner uuid.UUID
	Accessory
}

// AccessoryRequest is what can be set per accessory.
type AccessoryRequest struct {
	Quantity int  `json:"quantity"`
	Required bool `json:"required"`
}

// OfferAccessories adds up everything that goes along with one piece of root,
// including the accessories of accessories. An item counts as required if a
// chain of required links leads to it; then only those chains count. Inactive
// items are left out. links must not contain cycles.
func OfferAccessories(root uuid.UUID, links []AccessoryLink) []Accessory {
	children := map[uuid.UUID][]Accessory{}
	for _, link := range links {
		if link.IsActive {
			children[link.Owner] = append(children[link.Owner], link.Accessory)
		}
	}
	// Owners before accessories, so every quantity is final when it is passed on.
	order, seen := []uuid.UUID{}, map[uuid.UUID]bool{}
	var visit func(uuid.UUID)
	visit = func(id uuid.UUID) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, child := range children[id] {
			visit(child.EquipmentID)
		}
		order = append(order, id)
	}
	visit(root)
	slices.Reverse(order)

	required, suggested := map[uuid.UUID]int{root: 1}, map[uuid.UUID]int{}
	items := map[uuid.UUID]Accessory{}
	for _, owner := range order {
		for _, child := range children[owner] {
			id := child.EquipmentID
			items[id] = child
			fixed, optional := required[owner]*child.Quantity, suggested[owner]*child.Quantity
			if !child.Required {
				fixed, optional = 0, fixed+optional
			}
			required[id] = min(required[id]+fixed, maxOfferedQuantity)
			suggested[id] = min(suggested[id]+optional, maxOfferedQuantity)
		}
	}
	result := make([]Accessory, 0, len(items))
	for id, item := range items {
		item.Required, item.Quantity = true, required[id]
		if item.Quantity == 0 {
			item.Required, item.Quantity = false, suggested[id]
		}
		result = append(result, item)
	}
	slices.SortFunc(result, func(a, b Accessory) int {
		if a.Required != b.Required {
			if a.Required {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.EquipmentID.String(), b.EquipmentID.String()))
	})
	return result
}
