package domain

import (
	"math"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	VehicleTypeVan     = "van"
	VehicleTypeTruck   = "truck"
	VehicleTypeTrailer = "trailer"
	VehicleTypeCar     = "car"
)

var validVehicleTypes = map[string]bool{
	VehicleTypeVan: true, VehicleTypeTruck: true, VehicleTypeTrailer: true, VehicleTypeCar: true,
}

var validLicenseClasses = map[string]bool{
	"": true, "B": true, "B96": true, "BE": true, "C1": true, "C1E": true, "C": true, "CE": true,
}

// Vehicle states. "in_use" is derived from running tours and cannot be set.
const (
	VehicleAvailable   = "available"
	VehicleInUse       = "in_use"
	VehicleMaintenance = "maintenance"
	VehicleRetired     = "retired"
)

// Vehicle represents a transport vehicle owned by the tenant.
type Vehicle struct {
	ID                  uuid.UUID `json:"id"`
	TenantID            uuid.UUID `json:"tenant_id"`
	Name                string    `json:"name"`
	LicensePlate        string    `json:"license_plate,omitempty"`
	Type                string    `json:"type"`
	CapacityKg          *int      `json:"capacity_kg,omitempty"`
	CapacityDescription string    `json:"capacity_description,omitempty"`
	PayloadKg           int       `json:"payload_kg"`
	VolumeM3            float64   `json:"volume_m3"`
	LoadingLengthCm     *int      `json:"loading_length_cm"`
	LoadingWidthCm      *int      `json:"loading_width_cm"`
	LoadingHeightCm     *int      `json:"loading_height_cm"`
	LicenseClass        string    `json:"license_class,omitempty"`
	FuelType            string    `json:"fuel_type,omitempty"`
	FuelConsumption     int       `json:"fuel_consumption"`
	// OdometerKm is the reading entered on the vehicle; CurrentOdometerKm also
	// considers the readings recorded on its tours.
	OdometerKm        *int    `json:"odometer_km"`
	CurrentOdometerKm *int    `json:"current_odometer_km"`
	HUDueDate         *string `json:"hu_due_date"`
	UVVDueDate        *string `json:"uvv_due_date"`
	// KmRateCents is the suggested price per kilometre for the customer.
	KmRateCents   *int      `json:"km_rate_cents"`
	IsActive      bool      `json:"is_active"`
	InMaintenance bool      `json:"-"`
	InUse         bool      `json:"-"`
	Status        string    `json:"status"`
	Notes         string    `json:"notes,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// DeriveStatus sets the visible status from the stored flags and running tours.
func (v *Vehicle) DeriveStatus() {
	switch {
	case !v.IsActive:
		v.Status = VehicleRetired
	case v.InUse:
		v.Status = VehicleInUse
	case v.InMaintenance:
		v.Status = VehicleMaintenance
	default:
		v.Status = VehicleAvailable
	}
}

// ChangeStatus applies a manual status change. openTours counts all tours that
// are not completed or cancelled.
func (v *Vehicle) ChangeStatus(target string, openTours int) error {
	if target != VehicleAvailable && target != VehicleMaintenance && target != VehicleRetired {
		return ErrInvalidVehicleStatus
	}
	v.DeriveStatus()
	if v.Status == VehicleInUse {
		return ErrVehicleInUse
	}
	if v.Status == target {
		return ErrVehicleStatusUnchanged
	}
	if target == VehicleMaintenance && v.Status == VehicleRetired {
		return ErrVehicleRetired
	}
	if target == VehicleRetired && openTours > 0 {
		return ErrVehicleHasOpenTours
	}
	v.IsActive = target != VehicleRetired
	v.InMaintenance = target == VehicleMaintenance
	v.DeriveStatus()
	return nil
}

// Validate checks all user supplied vehicle data.
func (v *Vehicle) Validate() error {
	if v.Name == "" || utf8.RuneCountInString(v.Name) > 255 {
		return ErrMissingVehicleName
	}
	if utf8.RuneCountInString(v.LicensePlate) > 50 {
		return ErrInvalidLicensePlate
	}
	if !validVehicleTypes[v.Type] {
		return ErrInvalidVehicleType
	}
	if !validLicenseClasses[v.LicenseClass] {
		return ErrInvalidLicenseClass
	}
	if v.PayloadKg < 0 || v.PayloadKg > 100000 || v.VolumeM3 < 0 || v.VolumeM3 > 10000 || v.FuelConsumption < 0 ||
		!within(v.CapacityKg, 100000) || !within(v.OdometerKm, 9999999) || !within(v.KmRateCents, 100000) ||
		!within(v.LoadingLengthCm, 3000) || !within(v.LoadingWidthCm, 3000) || !within(v.LoadingHeightCm, 3000) {
		return ErrInvalidVehicleValue
	}
	for _, date := range []*string{v.HUDueDate, v.UVVDueDate} {
		if date == nil {
			continue
		}
		if _, err := time.Parse(time.DateOnly, *date); err != nil {
			return ErrInvalidDate
		}
	}
	if tooLong(v.Notes, v.CapacityDescription) {
		return ErrTextTooLong
	}
	return nil
}

func within(value *int, maximum int) bool {
	return value == nil || (*value >= 0 && *value <= maximum)
}

func tooLong(texts ...string) bool {
	for _, text := range texts {
		if utf8.RuneCountInString(text) > 2000 {
			return true
		}
	}
	return false
}

func round3(value float64) float64 { return math.Round(value*1000) / 1000 }
