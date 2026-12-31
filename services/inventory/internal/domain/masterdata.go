package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type EquipmentInput struct {
	CategoryID       *uuid.UUID      `json:"category_id"`
	EquipmentTypeID  *uuid.UUID      `json:"equipment_type_id"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	SKU              string          `json:"sku"`
	Barcode          string          `json:"barcode"`
	SerialNumber     string          `json:"serial_number"`
	QuantityTotal    int             `json:"quantity_total"`
	RentalPriceDay   int64           `json:"rental_price_day"`
	RentalPriceWeek  int64           `json:"rental_price_week"`
	ReplacementValue int64           `json:"replacement_value"`
	PurchasePrice    int64           `json:"purchase_price"`
	WeightGrams      *int            `json:"weight_grams"`
	WidthMM          *int            `json:"width_mm"`
	HeightMM         *int            `json:"height_mm"`
	DepthMM          *int            `json:"depth_mm"`
	PurchaseDate     *string         `json:"purchase_date"`
	Manufacturer     string          `json:"manufacturer"`
	Model            string          `json:"model"`
	ImageURL         string          `json:"image_url"`
	CustomFields     json.RawMessage `json:"custom_fields"`
	Notes            string          `json:"notes"`
	Kind             string          `json:"kind,omitempty"`
	Unit             string          `json:"unit,omitempty"`
	MinimumStock     int             `json:"minimum_stock,omitempty"`
	ShopVisible      bool            `json:"shop_visible,omitempty"`
	ShopDescription  string          `json:"shop_description,omitempty"`
}

type TypeInput struct {
	CategoryID              *uuid.UUID      `json:"category_id"`
	Name                    string          `json:"name"`
	Description             string          `json:"description"`
	DefaultRentalPriceDay   int64           `json:"default_rental_price_day"`
	DefaultRentalPriceWeek  int64           `json:"default_rental_price_week"`
	DefaultReplacementValue int64           `json:"default_replacement_value"`
	Specifications          json.RawMessage `json:"specifications"`
}

type ItemBatch struct {
	Count       int    `json:"count"`
	NamePrefix  string `json:"name_prefix"`
	StartNumber *int   `json:"start_number"`
}

type CreateEquipmentCommand struct {
	OperationID uuid.UUID      `json:"operation_id"`
	Equipment   EquipmentInput `json:"equipment"`
}

type CreateTypeCommand struct {
	OperationID  uuid.UUID  `json:"operation_id"`
	Type         TypeInput  `json:"type"`
	InitialItems *ItemBatch `json:"initial_items"`
}

type AddTypeItemsCommand struct {
	OperationID       uuid.UUID `json:"operation_id"`
	ExpectedUpdatedAt string    `json:"expected_updated_at"`
	Items             ItemBatch `json:"items"`
}

type MetadataCommand struct {
	OperationID       uuid.UUID                  `json:"operation_id"`
	ExpectedUpdatedAt string                     `json:"expected_updated_at"`
	Changes           map[string]json.RawMessage `json:"changes"`
}

type CreateEquipmentReceipt struct {
	OperationID uuid.UUID  `json:"operation_id"`
	Action      string     `json:"action"`
	ActorID     uuid.UUID  `json:"actor_id"`
	AcceptedAt  time.Time  `json:"accepted_at"`
	Equipment   *Equipment `json:"equipment"`
}

type TypeItemsReceipt struct {
	OperationID   uuid.UUID      `json:"operation_id"`
	Action        string         `json:"action"`
	ActorID       uuid.UUID      `json:"actor_id"`
	AcceptedAt    time.Time      `json:"accepted_at"`
	EquipmentType *EquipmentType `json:"equipment_type"`
	Items         []*Equipment   `json:"items"`
}

type AddTypeItemsReceipt struct {
	OperationID     uuid.UUID    `json:"operation_id"`
	Action          string       `json:"action"`
	ActorID         uuid.UUID    `json:"actor_id"`
	AcceptedAt      time.Time    `json:"accepted_at"`
	EquipmentTypeID uuid.UUID    `json:"equipment_type_id"`
	UpdatedAt       time.Time    `json:"updated_at"`
	Items           []*Equipment `json:"items"`
}

type EquipmentMetadataReceipt struct {
	OperationID uuid.UUID  `json:"operation_id"`
	Action      string     `json:"action"`
	ActorID     uuid.UUID  `json:"actor_id"`
	AcceptedAt  time.Time  `json:"accepted_at"`
	Before      *Equipment `json:"before"`
	After       *Equipment `json:"after"`
}

type TypeMetadataReceipt struct {
	OperationID uuid.UUID      `json:"operation_id"`
	Action      string         `json:"action"`
	ActorID     uuid.UUID      `json:"actor_id"`
	AcceptedAt  time.Time      `json:"accepted_at"`
	Before      *EquipmentType `json:"before"`
	After       *EquipmentType `json:"after"`
}
