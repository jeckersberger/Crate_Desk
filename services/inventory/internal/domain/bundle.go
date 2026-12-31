package domain

import (
	"time"

	"github.com/google/uuid"
)

// Bundle represents a pre-defined set of equipment types that are commonly
// rented together (e.g. "PA System Basic", "Lighting Rig Large").
type Bundle struct {
	ID          uuid.UUID  `json:"id"`
	TenantID    uuid.UUID  `json:"tenant_id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	CategoryID  *uuid.UUID `json:"category_id,omitempty"`
	IsActive    bool       `json:"is_active"`
	// ShopVisible and ShopDescription are for the public web shop.
	ShopVisible     bool   `json:"shop_visible"`
	ShopDescription string `json:"shop_description"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	// Items is populated when fetching a bundle by ID (eager load).
	Items []*BundleItem `json:"items,omitempty"`
}

// BundleItem links an equipment type to a bundle with quantity and ordering.
type BundleItem struct {
	ID                uuid.UUID `json:"id"`
	BundleID          uuid.UUID `json:"bundle_id"`
	EquipmentTypeID   uuid.UUID `json:"equipment_type_id"`
	EquipmentTypeName string    `json:"equipment_type_name,omitempty"`
	Quantity          int       `json:"quantity"`
	IsOptional        bool      `json:"is_optional"`
	Notes             string    `json:"notes,omitempty"`
	SortOrder         int       `json:"sort_order"`
}
