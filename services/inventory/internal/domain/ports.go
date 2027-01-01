package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Filter
// ---------------------------------------------------------------------------

// EquipmentFilter holds optional criteria for listing equipment.
type EquipmentFilter struct {
	// IDs selects exactly these items.
	IDs        []uuid.UUID `json:"ids,omitempty"`
	CategoryID *uuid.UUID  `json:"category_id,omitempty"`
	TypeID     *uuid.UUID  `json:"type_id,omitempty"`
	Status     *string     `json:"status,omitempty"`
	Condition  *string     `json:"condition,omitempty"`
	Search     *string     `json:"search,omitempty"`
	SearchSKU  bool        `json:"search_sku,omitempty"`
	// Held selects items with (true) or without (false) an active rental hold.
	Held *bool `json:"held,omitempty"`
	// Loan selects only (true) or no (false) devices of partner companies.
	Loan    *bool `json:"loan,omitempty"`
	Page    int   `json:"page"`
	PerPage int   `json:"per_page"`
}

// ---------------------------------------------------------------------------
// Repository ports (driven / secondary adapters)
// ---------------------------------------------------------------------------

// EquipmentRepository defines persistence operations for Equipment aggregates.
type EquipmentRepository interface {
	Create(ctx context.Context, equipment *Equipment) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Equipment, error)
	GetByBarcode(ctx context.Context, tenantID uuid.UUID, barcode string) (*Equipment, error)
	GetByRFID(ctx context.Context, tenantID uuid.UUID, rfidTag string) (*Equipment, error)
	GetBySerialNumber(ctx context.Context, tenantID uuid.UUID, serialNumber string) (*Equipment, error)
	ResolveCandidates(ctx context.Context, tenantID uuid.UUID, identifier, kind string, projectID *uuid.UUID) ([]ScanCandidate, error)
	// MatchCodes finds own active devices by barcode, serial or article number, without regard to case.
	MatchCodes(ctx context.Context, tenantID uuid.UUID, codes []string) ([]CodeMatch, error)
	List(ctx context.Context, tenantID uuid.UUID, filter EquipmentFilter) ([]*Equipment, int64, error)
	Update(ctx context.Context, equipment *Equipment) error
	UpdateStatus(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, status string) error
	UpdateCondition(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, condition string) error
	AssignRFID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, rfidTag string) error
	Deactivate(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	Search(ctx context.Context, tenantID uuid.UUID, query string, page int, perPage int) ([]*Equipment, int64, error)
}

// CategoryRepository defines persistence operations for Category aggregates.
type CategoryRepository interface {
	Create(ctx context.Context, category *Category) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Category, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*Category, error)
	Update(ctx context.Context, category *Category) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	HasChildren(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (bool, error)
	HasEquipment(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (bool, error)
}

// EquipmentTypeRepository defines persistence operations for EquipmentType aggregates.
type EquipmentTypeRepository interface {
	Create(ctx context.Context, equipmentType *EquipmentType) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*EquipmentType, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*EquipmentType, error)
	Update(ctx context.Context, equipmentType *EquipmentType) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}

// FlightcaseRepository defines persistence operations for Flightcase aggregates.
type FlightcaseRepository interface {
	Create(ctx context.Context, flightcase *Flightcase) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Flightcase, error)
	List(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*Flightcase, int64, error)
	Update(ctx context.Context, flightcase *Flightcase) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	AddItem(ctx context.Context, item *FlightcaseItem) error
	RemoveItem(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, caseID uuid.UUID) error
	GetItems(ctx context.Context, flightcaseID uuid.UUID, tenantID uuid.UUID) ([]*FlightcaseItem, error)
}

// EquipmentHistoryRepository defines persistence operations for equipment audit history.
type EquipmentHistoryRepository interface {
	Record(ctx context.Context, entry *EquipmentHistory) error
	ListByEquipment(ctx context.Context, equipmentID uuid.UUID, tenantID uuid.UUID, page int, perPage int) ([]*EquipmentHistory, int64, error)
}

// AvailabilityRepository defines queries for the equipment availability feature.
type AvailabilityRepository interface {
	GetEquipmentAvailability(ctx context.Context, tenantID uuid.UUID, equipmentID uuid.UUID, from time.Time, to time.Time) (*EquipmentAvailability, error)
	// GetEquipmentAvailabilities answers several devices at once, in the given order.
	GetEquipmentAvailabilities(ctx context.Context, tenantID uuid.UUID, windows []EquipmentWindow) ([]*EquipmentAvailability, error)
	// GetTypeAvailability returns per-type availability summaries for a tenant
	// within the given date range, optionally filtered by category.
	GetTypeAvailability(ctx context.Context, tenantID uuid.UUID, filter AvailabilityFilter) ([]TypeAvailabilitySummary, error)

	// GetEquipmentBookings returns booking periods for a single equipment item
	// overlapping the given date range.
	GetEquipmentBookings(ctx context.Context, tenantID uuid.UUID, equipmentID uuid.UUID, from time.Time, to time.Time) ([]EquipmentBooking, error)

	// ListShortages returns equipment whose bookings and open demand exceed the
	// rentable stock within the range.
	ListShortages(ctx context.Context, tenantID uuid.UUID, from time.Time, to time.Time) ([]EquipmentShortage, error)
}

// BundleRepository defines persistence operations for Bundle aggregates.
type BundleRepository interface {
	Create(ctx context.Context, bundle *Bundle) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Bundle, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*Bundle, error)
	Update(ctx context.Context, bundle *Bundle) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	AddItem(ctx context.Context, item *BundleItem) error
	RemoveItem(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, bundleID uuid.UUID) error
	GetItems(ctx context.Context, bundleID uuid.UUID, tenantID uuid.UUID) ([]*BundleItem, error)
}

// PriceRuleRepository speichert Preisregeln und lädt die Grundlagen der Berechnung.
type PriceRuleRepository interface {
	// Create und Update prüfen, dass Gerät oder Kategorie zum Mandanten gehört
	// und dass es dafür keine zweite aktive Regel gibt.
	Create(ctx context.Context, rule *PriceRule) error
	Update(ctx context.Context, rule *PriceRule) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*PriceRule, error)
	List(ctx context.Context, tenantID uuid.UUID, filter PriceRuleFilter) ([]*PriceRule, int64, error)
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	// LoadBasis lädt Regeln, Kategorien und Faktoren sowie die genannten Geräte und Sets.
	LoadBasis(ctx context.Context, tenantID uuid.UUID, equipmentIDs []uuid.UUID, bundleIDs []uuid.UUID) (*PriceBasis, error)
	// LoadTypes lädt Gerätetypen mit ihrem Preis und ihren nutzbaren Stücken.
	LoadTypes(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]PricedType, error)
	Factors(ctx context.Context, tenantID uuid.UUID) ([]DurationTier, error)
	SaveFactors(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, factors []DurationTier) error
	// BillingDay sagt, wie die Firma Miettage zählt: rental.BillingCalendar oder rental.BillingHours24.
	BillingDay(ctx context.Context, tenantID uuid.UUID) (string, error)
	SaveBillingDay(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, mode string) error
}

// PriceRuleFilter schränkt die Liste der Preisregeln ein.
type PriceRuleFilter struct {
	EquipmentID *uuid.UUID
	CategoryID  *uuid.UUID
	Page        int
	PerPage     int
}

// CustomerDiscounts liefert den festen Rabatt eines Kunden in Basispunkten.
// Der Kunde muss zum Mandanten gehören.
type CustomerDiscounts interface {
	CustomerDiscount(ctx context.Context, authorization string, tenantID uuid.UUID, customerID uuid.UUID) (int64, error)
}
