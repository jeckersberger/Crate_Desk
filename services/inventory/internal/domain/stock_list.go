package domain

import (
	"time"

	"github.com/google/uuid"
)

// StockPlace is the warehouse service's description of one storage place.
type StockPlace struct {
	LocationID    uuid.UUID  `json:"location_id"`
	Code          string     `json:"code"`
	WarehouseID   *uuid.UUID `json:"warehouse_id"`
	WarehouseName string     `json:"warehouse_name"`
	IsActive      bool       `json:"is_active"`
}

// Stock states of a list row, worst first.
const (
	StockEmpty = "empty" // nothing left although stock is expected
	StockLow   = "low"   // below the minimum
	StockOut   = "out"   // a device of which every piece is issued or blocked
	StockOK    = "ok"
)

// StockListFilter selects and sorts articles of the warehouse overview.
type StockListFilter struct {
	Search      string
	CategoryID  *uuid.UUID
	WarehouseID *uuid.UUID
	LocationID  *uuid.UUID
	Kind        string
	Low         bool
	Sort        string
	Descending  bool
	Page        int
	PerPage     int
}

// StockListItem deliberately carries no prices: every role may read the list.
type StockListItem struct {
	EquipmentID  uuid.UUID  `json:"equipment_id"`
	Name         string     `json:"name"`
	SKU          string     `json:"sku"`
	Barcode      string     `json:"barcode"`
	LoanPartner  string     `json:"loan_partner,omitempty"` // owner of a borrowed device
	Kind         string     `json:"kind"`
	Unit         string     `json:"unit"`
	CategoryID   *uuid.UUID `json:"category_id"`
	CategoryName string     `json:"category_name"`
	InStock      int64      `json:"in_stock"`
	Issued       int64      `json:"issued"`
	Blocked      int64      `json:"blocked"`
	InTransit    int64      `json:"in_transit"`
	MinimumStock int64      `json:"minimum_stock"`
	Status       string     `json:"status"`
	// InSelection is the stock in the chosen warehouse or place, null without that filter.
	InSelection *int64                  `json:"in_selection"`
	Unassigned  int64                   `json:"unassigned"`
	Places      []StockListPlace        `json:"places"`
	Minimums    []StockWarehouseMinimum `json:"warehouse_minimums"`
}

type StockListPlace struct {
	LocationID    uuid.UUID  `json:"location_id"`
	Code          string     `json:"code"`
	WarehouseID   *uuid.UUID `json:"warehouse_id"`
	WarehouseName string     `json:"warehouse_name"`
	InStock       int64      `json:"in_stock"`
	Blocked       int64      `json:"blocked"`
}

// StockWarehouseMinimum is the optional minimum for one building.
type StockWarehouseMinimum struct {
	WarehouseID   uuid.UUID `json:"warehouse_id"`
	WarehouseName string    `json:"warehouse_name"`
	MinimumStock  int64     `json:"minimum_stock"`
	InStock       int64     `json:"in_stock"`
}

// StockMovement is one line of an article's history, whatever booked it.
type StockMovement struct {
	ID              uuid.UUID  `json:"id"`
	Action          string     `json:"action"`
	At              time.Time  `json:"at"`
	ActorID         *uuid.UUID `json:"actor_id"`
	Quantity        *int64     `json:"quantity"`
	ProjectID       *uuid.UUID `json:"project_id"`
	FromLocationID  *uuid.UUID `json:"from_location_id"`
	FromPlace       string     `json:"from_place"`
	ToLocationID    *uuid.UUID `json:"to_location_id"`
	ToPlace         string     `json:"to_place"`
	Reason          string     `json:"reason"`
	Reference       string     `json:"reference"`
	Disposition     string     `json:"disposition"`
	AvailableBefore *int64     `json:"available_before"`
	AvailableAfter  *int64     `json:"available_after"`
	TotalBefore     *int64     `json:"total_before"`
	TotalAfter      *int64     `json:"total_after"`
}

// PlaceStock says what still lies at a group of places.
type PlaceStock struct {
	Articles int64 `json:"articles"`
	Quantity int64 `json:"quantity"`
	// Arriving counts pieces of transfers on their way to these places.
	Arriving int64 `json:"arriving"`
}
