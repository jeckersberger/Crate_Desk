package domain

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// What can be offered in the web shop.
const (
	ShopDevice = "device" // one item without a type
	ShopType   = "type"   // all items of one equipment type
	ShopSet    = "set"
	// ShopMaxQuantity limits one position of a shop order.
	ShopMaxQuantity = 1000
	// MaxShopText is the longest text shown in the shop.
	MaxShopText = 5000
)

// ShopRef names one thing in the shop.
type ShopRef struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
}

func (r ShopRef) Valid() bool {
	return (r.Kind == ShopDevice || r.Kind == ShopType || r.Kind == ShopSet) && r.ID != uuid.Nil
}

// ShopItem is all the shop may learn about an item. The internal models must
// never be used here: they carry purchase prices, serial numbers and stock.
type ShopItem struct {
	ShopRef
	Name        string     `json:"name"`
	Description string     `json:"description"`
	CategoryID  *uuid.UUID `json:"category_id"`
	// PhotoTypes are equipment types whose photos also show the item.
	PhotoTypes []uuid.UUID `json:"photo_type_ids"`
}

// ShopCategory is a category that leads to at least one item of the shop.
type ShopCategory struct {
	ID       uuid.UUID  `json:"id"`
	Name     string     `json:"name"`
	ParentID *uuid.UUID `json:"parent_id"`
}

// ShopFilter selects items; Visible nil means all of them (staff only).
type ShopFilter struct {
	Search   string
	Category *uuid.UUID
	Kind     string
	Visible  *bool
	Page     int
	PerPage  int
}

// ShopStaffItem is a row of the staff overview "Was steht im Shop".
type ShopStaffItem struct {
	ShopItem
	Category    string `json:"category"`
	Visible     bool   `json:"visible"`
	DayPriceNet *int64 `json:"day_price_net"`
}

// ShopContent is something that always goes along with a position.
type ShopContent struct {
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Quantity int    `json:"quantity"`
}

// ShopSuggestion is an accessory the customer may add; it is itself in the shop.
type ShopSuggestion struct {
	ShopItem
	Quantity int `json:"quantity"`
}

type ShopDetail struct {
	ShopItem
	Included    []ShopContent    `json:"included"`
	Suggestions []ShopSuggestion `json:"suggestions"`
}

// ShopPart is a concrete item needed for one piece of a position.
type ShopPart struct {
	EquipmentID uuid.UUID
	Name        string
	Unit        string
	PerPiece    int
	Included    bool // goes along without being ordered itself
}

// ShopTypePart needs any items of one type.
type ShopTypePart struct {
	TypeID     uuid.UUID
	Main       bool // the ordered article itself, not something inside a set
	Name       string
	PerPiece   int
	Candidates []ShopPart
}

// ShopNeed is what one piece of a position takes from the stock.
type ShopNeed struct {
	Item  ShopItem
	Unit  string
	Parts []ShopPart
	Types []ShopTypePart
}

func (n ShopNeed) Included() []ShopContent {
	result := []ShopContent{}
	for _, part := range n.Parts {
		if part.Included {
			result = append(result, ShopContent{Name: part.Name, Unit: part.Unit, Quantity: part.PerPiece})
		}
	}
	for _, part := range n.Types {
		if !part.Main {
			result = append(result, ShopContent{Name: part.Name, Unit: "Stück", Quantity: part.PerPiece})
		}
	}
	return result
}

// ShopDemand asks for free pieces among interchangeable items. Reading may stop
// as soon as enough are found.
type ShopDemand struct {
	Items  []uuid.UUID
	Needed int64
}

// ShopStockDemand sums up what the positions could take from the stock at most.
func ShopStockDemand(needs []ShopNeed, quantities []int) []ShopDemand {
	kinds, members, known := map[uuid.UUID]*ShopDemand{}, map[uuid.UUID]*ShopDemand{}, map[uuid.UUID]bool{}
	result := []*ShopDemand{}
	for i, need := range needs {
		for _, kind := range need.Types {
			demand := kinds[kind.TypeID]
			if demand == nil {
				demand = &ShopDemand{}
				for _, candidate := range kind.Candidates {
					demand.Items = append(demand.Items, candidate.EquipmentID)
					members[candidate.EquipmentID] = demand
				}
				kinds[kind.TypeID], result = demand, append(result, demand)
			}
			demand.Needed += int64(kind.PerPiece) * int64(quantities[i])
		}
	}
	for i, need := range needs {
		for _, part := range need.Parts {
			quantity := int64(part.PerPiece) * int64(quantities[i])
			if demand := members[part.EquipmentID]; demand != nil {
				demand.Needed += quantity // the same item is also wanted by name
			}
			if !known[part.EquipmentID] {
				known[part.EquipmentID], result = true, append(result, &ShopDemand{Items: []uuid.UUID{part.EquipmentID}, Needed: quantity})
			}
		}
	}
	demands := make([]ShopDemand, len(result))
	for i, demand := range result {
		demands[i] = *demand
	}
	return demands
}

// ShopAllocation is the concrete stock proposed for a position.
type ShopAllocation struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Name        string    `json:"name"`
	Unit        string    `json:"unit"`
	Quantity    int       `json:"quantity"`
	Included    bool      `json:"included"`
}

// Take answers how many of the wanted pieces are possible and removes them from
// free, so positions of one cart do not promise the same item twice.
func (n ShopNeed) Take(free map[uuid.UUID]int64, wanted int) int {
	possible := int64(wanted)
	for _, part := range n.Parts {
		possible = min(possible, max(free[part.EquipmentID], 0)/int64(part.PerPiece))
	}
	for _, kind := range n.Types {
		var sum int64
		for _, candidate := range kind.Candidates {
			sum += max(free[candidate.EquipmentID], 0)
		}
		possible = min(possible, sum/int64(kind.PerPiece))
	}
	if len(n.Parts)+len(n.Types) == 0 {
		possible = 0
	}
	for _, part := range n.Parts {
		free[part.EquipmentID] -= possible * int64(part.PerPiece)
	}
	for _, kind := range n.Types {
		take(kind, free, possible*int64(kind.PerPiece))
	}
	return int(possible)
}

func take(kind ShopTypePart, free map[uuid.UUID]int64, needed int64) []ShopAllocation {
	result := []ShopAllocation{}
	for _, candidate := range kind.Candidates {
		if quantity := min(needed, max(free[candidate.EquipmentID], 0)); quantity > 0 {
			free[candidate.EquipmentID] -= quantity
			needed -= quantity
			result = append(result, ShopAllocation{EquipmentID: candidate.EquipmentID, Name: candidate.Name, Unit: candidate.Unit, Quantity: int(quantity), Included: !kind.Main})
		}
	}
	return result
}

// Allocate turns a position into concrete items for a project. Single items keep
// the wanted quantity even if it is short: the project shows the shortage. For
// sets the part without a free item is returned as missing.
func (n ShopNeed) Allocate(free map[uuid.UUID]int64, wanted int) (allocations []ShopAllocation, missing []ShopContent) {
	allocations, missing = []ShopAllocation{}, []ShopContent{}
	for _, part := range n.Parts {
		quantity := part.PerPiece * wanted
		free[part.EquipmentID] -= int64(quantity)
		allocations = append(allocations, ShopAllocation{EquipmentID: part.EquipmentID, Name: part.Name, Unit: part.Unit, Quantity: quantity, Included: part.Included})
	}
	for _, kind := range n.Types {
		needed := int64(kind.PerPiece * wanted)
		for _, allocation := range take(kind, free, needed) {
			needed -= int64(allocation.Quantity)
			allocations = append(allocations, allocation)
		}
		if needed > 0 {
			missing = append(missing, ShopContent{Name: kind.Name, Unit: "Stück", Quantity: int(needed)})
		}
	}
	return allocations, missing
}

// ShopChange switches items on or off, or sets the text of a single one.
type ShopChange struct {
	Items       []ShopRef `json:"items"`
	Visible     *bool     `json:"visible"`
	Description *string   `json:"description"`
}

const maxShopChanges = 200

func (c *ShopChange) Validate() error {
	if len(c.Items) < 1 || len(c.Items) > maxShopChanges || slices.ContainsFunc(c.Items, func(r ShopRef) bool { return !r.Valid() }) {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Bitte 1 bis 200 Geräte oder Sets auswählen.")
	}
	if c.Visible == nil && c.Description == nil {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Es wurde keine Änderung angegeben.")
	}
	if c.Description != nil {
		if len(c.Items) != 1 {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Ein Text gehört immer zu genau einem Gerät oder Set.")
		}
		*c.Description = strings.TrimSpace(*c.Description)
		return ValidateShopText(*c.Description)
	}
	return nil
}

// ValidateShopText checks a text that will be shown in public.
func ValidateShopText(text string) error {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > MaxShopText {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Der Text für den Webshop darf höchstens 5.000 Zeichen lang sein.")
	}
	return nil
}
