package application

import (
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"time"
)

// ScanRequest holds the data for a single scan lookup.
type ScanRequest struct {
	DeviceID string `json:"device_id"`
	Barcode  string `json:"barcode,omitempty"`
	RFIDTag  string `json:"rfid_tag,omitempty"`
}

// CheckoutRequest holds the data for checking out equipment to a project (bulk).
type CheckoutRequest struct {
	OperationID string         `json:"operation_id,omitempty"`
	DeviceID    string         `json:"device_id"`
	ProjectID   uuid.UUID      `json:"project_id"`
	Items       []CheckoutItem `json:"items"`
}

// CheckoutItem represents a single item in a checkout request.
type CheckoutItem struct {
	SourceUnassigned bool       `json:"source_unassigned,omitempty"`
	LocationID       *uuid.UUID `json:"location_id,omitempty"`
	AllocationID     *uuid.UUID `json:"allocation_id,omitempty"`
	EventID          string     `json:"event_id,omitempty"`
	Quantity         int        `json:"quantity,omitempty"`
	EquipmentID      uuid.UUID  `json:"equipment_id"`
	Barcode          string     `json:"barcode,omitempty"`
	RFIDTag          string     `json:"rfid_tag,omitempty"`
}

// CheckinRequest holds the data for checking in equipment (bulk, with optional rating).
type CheckinRequest struct {
	OperationID string        `json:"operation_id,omitempty"`
	DeviceID    string        `json:"device_id"`
	ProjectID   *uuid.UUID    `json:"project_id,omitempty"`
	Items       []CheckinItem `json:"items"`
}

// CheckinItem represents a single item in a checkin request.
type CheckinItem struct {
	SourceUnassigned bool       `json:"source_unassigned,omitempty"`
	AllocationID     *uuid.UUID `json:"allocation_id,omitempty"`
	EventID          string     `json:"event_id,omitempty"`
	Quantity         int        `json:"quantity,omitempty"`
	Disposition      string     `json:"disposition,omitempty"`
	EquipmentID      uuid.UUID  `json:"equipment_id"`
	Barcode          string     `json:"barcode,omitempty"`
	RFIDTag          string     `json:"rfid_tag,omitempty"`
	LocationID       *uuid.UUID `json:"location_id,omitempty"`
	ConditionRating  *int       `json:"condition_rating,omitempty"`
	ConditionNotes   string     `json:"condition_notes,omitempty"`
}

// BulkSyncRequest holds an array of offline scan events to sync.
type BulkSyncRequest struct {
	Events []BulkScanEvent `json:"events"`
}

// BulkScanEvent represents a single event from the offline queue.
type BulkScanEvent struct {
	SourceUnassigned bool       `json:"source_unassigned,omitempty"`
	AllocationID     *uuid.UUID `json:"allocation_id,omitempty"`
	Quantity         int        `json:"quantity,omitempty"`
	Disposition      string     `json:"disposition,omitempty"`
	EventID          string     `json:"event_id,omitempty"` // Client-generated UUID for idempotency
	DeviceID         string     `json:"device_id"`
	Barcode          string     `json:"barcode,omitempty"`
	RFIDTag          string     `json:"rfid_tag,omitempty"`
	EquipmentID      *uuid.UUID `json:"equipment_id,omitempty"`
	Action           string     `json:"action"`
	ProjectID        *uuid.UUID `json:"project_id,omitempty"`
	LocationID       *uuid.UUID `json:"location_id,omitempty"`
	ConditionRating  *int       `json:"condition_rating,omitempty"`
	ConditionNotes   string     `json:"condition_notes,omitempty"`
	GPSLat           *float64   `json:"gps_lat,omitempty"`
	GPSLng           *float64   `json:"gps_lng,omitempty"`
	Timestamp        time.Time  `json:"timestamp"`
}

// BulkSyncResponse counts the outcomes and names one for every event sent.
// Only inserted + skipped == total means that everything is booked.
type BulkSyncResponse struct {
	Inserted int                 `json:"inserted"`
	Skipped  int                 `json:"skipped"`
	Rejected int                 `json:"rejected"`
	Total    int                 `json:"total"`
	Events   []*domain.ScanEvent `json:"events"`
	Results  []BulkEventResult   `json:"results"`
}

// BulkEventResult is the outcome of one event; Code and Message explain a rejection.
type BulkEventResult struct {
	EventID string `json:"event_id"`
	Status  string `json:"status"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// AdhocBookingRequest holds the data for a spontaneous booking.
type AdhocBookingRequest struct {
	SourceUnassigned bool       `json:"source_unassigned,omitempty"`
	AllocationID     *uuid.UUID `json:"allocation_id,omitempty"`
	EventID          string     `json:"event_id,omitempty"`
	OperationID      string     `json:"operation_id,omitempty"`
	Quantity         int        `json:"quantity,omitempty"`
	DeviceID         string     `json:"device_id"`
	Barcode          string     `json:"barcode,omitempty"`
	RFIDTag          string     `json:"rfid_tag,omitempty"`
	EquipmentID      *uuid.UUID `json:"equipment_id,omitempty"`
	ProjectID        *uuid.UUID `json:"project_id,omitempty"`
	LocationID       *uuid.UUID `json:"location_id,omitempty"`
	ConditionRating  *int       `json:"condition_rating,omitempty"`
	ConditionNotes   string     `json:"condition_notes,omitempty"`
	GPSLat           *float64   `json:"gps_lat,omitempty"`
	GPSLng           *float64   `json:"gps_lng,omitempty"`
}
