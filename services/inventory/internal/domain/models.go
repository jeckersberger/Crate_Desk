package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Equipment Status constants
// ---------------------------------------------------------------------------

const (
	StatusAvailable     = "available"
	StatusReserved      = "reserved"
	StatusCheckedOut    = "checked_out"
	StatusInTransit     = "in_transit"
	StatusInMaintenance = "in_maintenance"
	StatusDamaged       = "damaged"
	StatusRetired       = "retired"
)

// validStatuses is the set of all allowed equipment statuses.
var validStatuses = map[string]bool{
	StatusAvailable:     true,
	StatusReserved:      true,
	StatusCheckedOut:    true,
	StatusInTransit:     true,
	StatusInMaintenance: true,
	StatusDamaged:       true,
	StatusRetired:       true,
}

// ---------------------------------------------------------------------------
// Equipment Condition constants
// ---------------------------------------------------------------------------

const (
	ConditionOperational    = "operational"
	ConditionGood           = "good"
	ConditionFair           = "fair"
	ConditionDamaged        = "damaged"
	ConditionDecommissioned = "decommissioned"
)

// ---------------------------------------------------------------------------
// Equipment kind constants
// ---------------------------------------------------------------------------

const (
	KindDevice     = "device"
	KindConsumable = "consumable"

	// DefaultUnit counts single pieces.
	DefaultUnit = "Stück"
)

// validConditions is the set of all allowed equipment conditions.
var validConditions = map[string]bool{
	ConditionOperational:    true,
	ConditionGood:           true,
	ConditionFair:           true,
	ConditionDamaged:        true,
	ConditionDecommissioned: true,
}

// ---------------------------------------------------------------------------
// History Action constants
// ---------------------------------------------------------------------------

const (
	ActionCreated          = "created"
	ActionUpdated          = "updated"
	ActionStatusChanged    = "status_changed"
	ActionConditionChanged = "condition_changed"
	ActionRFIDAssigned     = "rfid_assigned"
	ActionCheckedOut       = "checked_out"
	ActionCheckedIn        = "checked_in"
)

// ---------------------------------------------------------------------------
// Domain models
// ---------------------------------------------------------------------------

// Category represents an equipment category with optional parent for nesting.
type Category struct {
	ID        uuid.UUID  `json:"id"`
	TenantID  uuid.UUID  `json:"tenant_id"`
	Name      string     `json:"name"`
	ParentID  *uuid.UUID `json:"parent_id,omitempty"`
	Icon      string     `json:"icon"`
	Color     string     `json:"color"`
	SortOrder int        `json:"sort_order"`
	// BufferHours keeps returned equipment unavailable for preparation.
	BufferHours int `json:"buffer_hours"`
	// ReadingKinds are the meter readings asked for at issue and return.
	ReadingKinds []string `json:"reading_kinds"`
	// CleanAfterReturn holds back the next issue until the material is clean.
	CleanAfterReturn bool      `json:"clean_after_return"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Equipment represents a single rentable piece of equipment.
type Equipment struct {
	ID              uuid.UUID  `json:"id"`
	TenantID        uuid.UUID  `json:"tenant_id"`
	CategoryID      *uuid.UUID `json:"category_id,omitempty"`
	EquipmentTypeID *uuid.UUID `json:"equipment_type_id,omitempty"`

	Name         string `json:"name"`
	Description  string `json:"description"`
	SKU          string `json:"sku"`
	Barcode      string `json:"barcode"`
	QRCode       string `json:"qr_code"`
	SerialNumber string `json:"serial_number"`
	RFIDTag      string `json:"rfid_tag"`

	// Kind separates devices that come back from consumables that do not.
	Kind         string `json:"kind"`
	Unit         string `json:"unit"`
	MinimumStock int    `json:"minimum_stock"`

	Status    string `json:"status"`
	Condition string `json:"condition"`

	QuantityTotal     int `json:"quantity_total"`
	QuantityAvailable int `json:"quantity_available"`
	QuantityBlocked   int `json:"quantity_blocked"`
	QuantityInTransit int `json:"quantity_in_transit"`
	// QuantityHeld is not rentable because of active workshop holds.
	QuantityHeld int             `json:"quantity_held"`
	Holds        []EquipmentHold `json:"holds"`

	RentalPriceDay   int64 `json:"rental_price_day"`
	RentalPriceWeek  int64 `json:"rental_price_week"`
	ReplacementValue int64 `json:"replacement_value"`

	WeightGrams *int `json:"weight_grams,omitempty"`
	WidthMM     *int `json:"width_mm,omitempty"`
	HeightMM    *int `json:"height_mm,omitempty"`
	DepthMM     *int `json:"depth_mm,omitempty"`

	LocationID *uuid.UUID `json:"location_id,omitempty"`

	PurchaseDate  *time.Time `json:"purchase_date,omitempty"`
	PurchasePrice int64      `json:"purchase_price"`

	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	ImageURL     string `json:"image_url"`

	// ShopVisible and ShopDescription are for the public web shop.
	ShopVisible     bool   `json:"shop_visible"`
	ShopDescription string `json:"shop_description"`

	// Loan is set for devices of a partner company.
	Loan *EquipmentLoan `json:"loan,omitempty"`

	CustomFields json.RawMessage `json:"custom_fields,omitempty"`
	Notes        string          `json:"notes"`

	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IsAvailable returns true when the equipment is in available status and active.
func (e *Equipment) IsAvailable() bool {
	return e.Status == StatusAvailable && e.IsActive
}

// ValidateStatus checks whether the given string is a valid equipment status.
func (e *Equipment) ValidateStatus(s string) bool {
	return validStatuses[s]
}

// ValidateCondition checks whether the given string is a valid equipment condition.
func (e *Equipment) ValidateCondition(c string) bool {
	return validConditions[c]
}

// EquipmentType defines a template / type for equipment with default pricing.
type EquipmentType struct {
	ID         uuid.UUID  `json:"id"`
	TenantID   uuid.UUID  `json:"tenant_id"`
	CategoryID *uuid.UUID `json:"category_id,omitempty"`

	Name        string `json:"name"`
	Description string `json:"description"`

	DefaultRentalPriceDay   int64 `json:"default_rental_price_day"`
	DefaultRentalPriceWeek  int64 `json:"default_rental_price_week"`
	DefaultReplacementValue int64 `json:"default_replacement_value"`

	Specifications json.RawMessage  `json:"specifications,omitempty"`
	ItemCount      int64            `json:"item_count"`
	StatusSummary  map[string]int64 `json:"status_summary"`

	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Flightcase represents a physical flight case that can hold multiple equipment items.
type Flightcase struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	Name        string    `json:"name"`
	Barcode     string    `json:"barcode"`
	QRCode      string    `json:"qr_code"`
	Description string    `json:"description"`
	WeightGrams *int      `json:"weight_grams,omitempty"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// FlightcaseItem links a piece of equipment to a flightcase.
type FlightcaseItem struct {
	ID           uuid.UUID `json:"id"`
	FlightcaseID uuid.UUID `json:"flightcase_id"`
	EquipmentID  uuid.UUID `json:"equipment_id"`
	Quantity     int       `json:"quantity"`
	SortOrder    int       `json:"sort_order"`
	CreatedAt    time.Time `json:"created_at"`
}

// EquipmentHistory records an auditable change to a piece of equipment.
type EquipmentHistory struct {
	ID          uuid.UUID       `json:"id"`
	TenantID    uuid.UUID       `json:"tenant_id"`
	EquipmentID uuid.UUID       `json:"equipment_id"`
	Action      string          `json:"action"`
	UserID      *uuid.UUID      `json:"user_id,omitempty"`
	Details     json.RawMessage `json:"details,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

// ---------------------------------------------------------------------------
// Price Rule domain
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Availability domain
// ---------------------------------------------------------------------------

// AvailabilityFilter holds query parameters for the availability overview endpoint.
type AvailabilityFilter struct {
	From       time.Time  `json:"from"`
	To         time.Time  `json:"to"`
	CategoryID *uuid.UUID `json:"category_id,omitempty"`
}

// TypeAvailabilitySummary aggregates availability for a single equipment type.
type TypeAvailabilitySummary struct {
	From                time.Time `json:"from"`
	To                  time.Time `json:"to"`
	AsOf                time.Time `json:"as_of"`
	Provenance          string    `json:"provenance"`
	Capacity            int64     `json:"capacity"`
	Blocked             int64     `json:"blocked"`
	Held                int64     `json:"held"`
	PreparedRemaining   int64     `json:"prepared_remaining"`
	QuantityOutstanding int64     `json:"quantity_outstanding"`
	EquipmentTypeID     uuid.UUID `json:"equipment_type_id"`
	Name                string    `json:"name"`
	TotalQuantity       int       `json:"total_quantity"`
	Reserved            int       `json:"reserved"`
	InMaintenance       int       `json:"in_maintenance"`
	InTransit           int       `json:"in_transit"`
	Available           int       `json:"available"`
	AvailabilityPct     int       `json:"availability_pct"`
}

// WarehouseAvailability shows equipment counts per warehouse.
type WarehouseAvailability struct {
	WarehouseID   uuid.UUID `json:"warehouse_id"`
	WarehouseName string    `json:"warehouse_name"`
	Available     int       `json:"available"`
	Reserved      int       `json:"reserved"`
	InMaintenance int       `json:"in_maintenance"`
	Total         int       `json:"total"`
}

// TypeAvailabilityByWarehouse extends TypeAvailabilitySummary with per-warehouse breakdown.
type TypeAvailabilityByWarehouse struct {
	TypeAvailabilitySummary
	ByWarehouse []WarehouseAvailability `json:"by_warehouse,omitempty"`
}

// EquipmentBooking represents a period during which a specific equipment item
// is reserved or checked out.
type EquipmentBooking struct {
	EquipmentID uuid.UUID  `json:"equipment_id"`
	Status      string     `json:"status"`
	StartDate   time.Time  `json:"start_date"`
	EndDate     time.Time  `json:"end_date"`
	ProjectID   *uuid.UUID `json:"project_id,omitempty"`
	ProjectName string     `json:"project_name,omitempty"`
}
