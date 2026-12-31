package domain

import (
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Scan Action constants
// ---------------------------------------------------------------------------

const (
	ActionScan          = "scan"
	ActionCheckout      = "checkout"
	ActionCheckin       = "checkin"
	ActionInventoryScan = "inventory_scan"
	ActionAdhocBooking  = "adhoc_booking"
)

// validActions is the set of all allowed scan actions.
var validActions = map[string]bool{
	ActionScan:          true,
	ActionCheckout:      true,
	ActionCheckin:       true,
	ActionInventoryScan: true,
	ActionAdhocBooking:  true,
}

// ValidAction checks whether the given string is a valid scan action.
func ValidAction(a string) bool {
	return validActions[a]
}

// ---------------------------------------------------------------------------
// Domain models
// ---------------------------------------------------------------------------

// ScanEvent represents a single scan event recorded by a scanner device.
type ScanEvent struct {
	CaseReference    *CaseReference `json:"case_reference,omitempty"`
	SourceUnassigned bool           `json:"source_unassigned,omitempty"`
	FromLocationID   *uuid.UUID     `json:"from_location_id"`
	ToLocationID     *uuid.UUID     `json:"to_location_id"`
	StockRevision    int64          `json:"stock_revision"`
	AllocationID     *uuid.UUID     `json:"allocation_id,omitempty"`
	Quantity         int            `json:"quantity"`
	Disposition      string         `json:"disposition,omitempty"`
	ID               uuid.UUID      `json:"id"`
	TenantID         uuid.UUID      `json:"tenant_id"`
	UserID           uuid.UUID      `json:"user_id"`
	DeviceID         string         `json:"device_id"`
	Barcode          string         `json:"barcode,omitempty"`
	RFIDTag          string         `json:"rfid_tag,omitempty"`
	EquipmentID      *uuid.UUID     `json:"equipment_id,omitempty"`
	SessionID        *uuid.UUID     `json:"session_id,omitempty"`
	Action           string         `json:"action"`
	ProjectID        *uuid.UUID     `json:"project_id,omitempty"`
	LocationID       *uuid.UUID     `json:"location_id,omitempty"`
	ConditionRating  *int           `json:"condition_rating,omitempty"`
	ConditionNotes   string         `json:"condition_notes,omitempty"`
	GPSLat           *float64       `json:"gps_lat,omitempty"`
	GPSLng           *float64       `json:"gps_lng,omitempty"`
	Timestamp        time.Time      `json:"timestamp"`
	SyncedAt         time.Time      `json:"synced_at"`
	CreatedAt        time.Time      `json:"created_at"`
}

// ---------------------------------------------------------------------------
// Session Type constants
// ---------------------------------------------------------------------------

const (
	SessionTypeCheckout  = "checkout"
	SessionTypeCheckin   = "checkin"
	SessionTypeInventory = "inventory"
)

// validSessionTypes is the set of all allowed session types.
var validSessionTypes = map[string]bool{
	SessionTypeCheckout:  true,
	SessionTypeCheckin:   true,
	SessionTypeInventory: true,
}

// ValidSessionType checks whether the given string is a valid session type.
func ValidSessionType(t string) bool {
	return validSessionTypes[t]
}

// ---------------------------------------------------------------------------
// Session Status constants
// ---------------------------------------------------------------------------

const (
	SessionStatusActive    = "active"
	SessionStatusCompleted = "completed"
)

// ScanSession represents a scan session grouping multiple scans.
type ScanSession struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"tenant_id"`
	SessionType   string     `json:"session_type"`
	ProjectID     *uuid.UUID `json:"project_id,omitempty"`
	StartedBy     uuid.UUID  `json:"started_by"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	ItemsCount    int        `json:"items_count"`
	SignatureData string     `json:"signature_data,omitempty"`
	Status        string     `json:"status"`
	CreatedAt     time.Time  `json:"created_at"`
}

// ScannerDevice represents a registered scanner device.
type ScannerDevice struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"tenant_id"`
	DeviceID      string     `json:"device_id"`
	DeviceName    string     `json:"device_name"`
	DeviceType    string     `json:"device_type"`
	FCMToken      string     `json:"fcm_token,omitempty"`
	RingRequested bool       `json:"ring_requested"`
	LastSeen      *time.Time `json:"last_seen,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	// AppVersion and AppVersionCode are empty for app versions that do not report them.
	AppVersion     string `json:"app_version,omitempty"`
	AppVersionCode int    `json:"app_version_code,omitempty"`
	// UpdateVersionCode is the version last requested for this device.
	UpdateVersionCode int        `json:"-"`
	UpdateRequestedAt *time.Time `json:"update_requested_at,omitempty"`
	UpdatePending     bool       `json:"update_pending"`
}

// HasPendingUpdate reports whether a requested update is not installed yet.
func (d *ScannerDevice) HasPendingUpdate() bool {
	return d.UpdateVersionCode > d.AppVersionCode
}

// RFIDGateEvent represents a bulk RFID read from a walk-through gate.
type RFIDGateEvent struct {
	EventID      string     `json:"event_id,omitempty"`
	OperationID  string     `json:"operation_id,omitempty"`
	ProjectID    *uuid.UUID `json:"project_id,omitempty"`
	Disposition  string     `json:"disposition,omitempty"`
	GateID       string     `json:"gate_id"`
	Direction    string     `json:"direction"` // "in" or "out"
	DetectedTags []RFIDRead `json:"detected_tags"`
	DeviceID     string     `json:"device_id,omitempty"`
}

// RFIDRead represents a single RFID tag detection.
type RFIDRead struct {
	EPC     string `json:"epc"`     // Electronic Product Code
	TID     string `json:"tid"`     // Transponder ID (unique per tag)
	RSSI    int    `json:"rssi"`    // Signal strength
	Antenna int    `json:"antenna"` // Which antenna detected it
}

// RFIDGateResult reports the outcome of processing a gate event.
type RFIDGateResult struct {
	ProcessedCount int               `json:"processed_count"`
	MatchedItems   []RFIDMatchedItem `json:"matched_items"`
	UnknownTags    []string          `json:"unknown_tags"`
	// AmbiguousTags belong to an own and a borrowed device and were not booked.
	AmbiguousTags []string `json:"ambiguous_tags"`
}

// RFIDMatchedItem is an equipment item matched from an RFID tag.
type RFIDMatchedItem struct {
	EPC           string    `json:"epc"`
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name"`
	Direction     string    `json:"direction"`
}
