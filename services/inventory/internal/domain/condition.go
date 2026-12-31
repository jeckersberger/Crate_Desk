package domain

import (
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Kinds of meter readings a category can ask for.
const (
	ReadingHours = "hours"
	ReadingKm    = "km"
	ReadingFuel  = "fuel"
	ReadingCount = "count"
)

// ReadingKinds lists all kinds in the order they are shown.
var ReadingKinds = []string{ReadingHours, ReadingKm, ReadingFuel, ReadingCount}

// Moments of a reading.
const (
	ReadingAtCheckout = "checkout"
	ReadingAtCheckin  = "checkin"
	ReadingManual     = "manual"
)

// Reading is one meter reading of a single device.
type Reading struct {
	ID          uuid.UUID  `json:"id"`
	EquipmentID uuid.UUID  `json:"equipment_id"`
	Kind        string     `json:"kind"`
	Value       float64    `json:"value"`
	Moment      string     `json:"moment"`
	ProjectID   *uuid.UUID `json:"project_id,omitempty"`
	Note        string     `json:"note"`
	RecordedBy  uuid.UUID  `json:"recorded_by"`
	RecordedAt  time.Time  `json:"recorded_at"`
}

// ReadingRequest is a new reading; ID makes a repeated request harmless.
type ReadingRequest struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind"`
	Value     float64    `json:"value"`
	Moment    string     `json:"moment"`
	ProjectID *uuid.UUID `json:"project_id"`
	Note      string     `json:"note"`
	// Lower accepts a value below the last one, for example after a new meter.
	Lower bool `json:"lower"`
}

// Valid reports whether the request can be stored for any device.
func (r ReadingRequest) Valid() bool {
	moment := r.Moment == ReadingManual && r.ProjectID == nil ||
		(r.Moment == ReadingAtCheckout || r.Moment == ReadingAtCheckin) && r.ProjectID != nil && *r.ProjectID != uuid.Nil
	limit := 99_999_999.9
	if r.Kind == ReadingFuel {
		limit = 100
	}
	return r.ID != uuid.Nil && slices.Contains(ReadingKinds, r.Kind) && moment && r.Value >= 0 && r.Value <= limit &&
		utf8.ValidString(r.Note) && utf8.RuneCountInString(r.Note) <= 500
}

// ReadingDevice is a single device of a project whose category asks for readings.
type ReadingDevice struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Name        string    `json:"name"`
	Kinds       []string  `json:"kinds"`
	CheckedOut  bool      `json:"checked_out"`
	Returned    bool      `json:"returned"`
	// Last is the newest reading outside this project, to compare with.
	Last     map[string]float64 `json:"last"`
	Readings []Reading          `json:"readings"`
}

// EquipmentReadings are the readings of one device and what its category asks for.
type EquipmentReadings struct {
	Kinds    []string  `json:"kinds"`
	Readings []Reading `json:"readings"`
}

// Cleaning is returned material that waits to be cleaned.
type Cleaning struct {
	ID            uuid.UUID  `json:"id"`
	EquipmentID   uuid.UUID  `json:"equipment_id"`
	EquipmentName string     `json:"equipment_name"`
	Barcode       string     `json:"barcode"`
	Unit          string     `json:"unit"`
	ProjectID     *uuid.UUID `json:"project_id,omitempty"`
	Quantity      int        `json:"quantity"`
	Cleaned       int        `json:"cleaned"`
	ReturnedAt    time.Time  `json:"returned_at"`
}
