package domain

import (
	"time"

	"github.com/google/uuid"
)

// EquipmentLoan marks a device that a partner company lends to this one.
type EquipmentLoan struct {
	ID      uuid.UUID `json:"id"`
	Partner string    `json:"partner"`
	// The device can only be used from From up to Until.
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
	// The partner's codes, as they stick to the device.
	Barcode      string `json:"barcode"`
	RFIDTag      string `json:"rfid_tag"`
	SerialNumber string `json:"serial_number"`
}

// ScanCandidate is one of several devices with the scanned code.
type ScanCandidate struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Origin string    `json:"origin"` // "Eigenes Gerät" or "Leihgerät von …"
	Loan   bool      `json:"loan"`
}

// Origin says in one phrase whom a device belongs to.
func Origin(partner string) string {
	if partner == "" {
		return "Eigenes Gerät"
	}
	return "Leihgerät von " + partner
}

// LoanDevice is one device of the lending company as it reports it.
type LoanDevice struct {
	SourceID     uuid.UUID `json:"source_id"`
	Name         string    `json:"name"`
	Unit         string    `json:"unit"`
	Quantity     int       `json:"quantity"`
	Barcode      string    `json:"barcode"`
	RFIDTag      string    `json:"rfid_tag"`
	SerialNumber string    `json:"serial_number"`
	// Back means that the lending company has booked its return.
	Back bool `json:"back"`
}

// LoanSync is the complete state of one loan. Applying it again changes nothing.
type LoanSync struct {
	TenantID  uuid.UUID    `json:"tenant_id"`
	ActorID   uuid.UUID    `json:"actor_id"`
	LoanID    uuid.UUID    `json:"loan_id"`
	Partner   string       `json:"partner"`
	ProjectID uuid.UUID    `json:"project_id"`
	From      time.Time    `json:"from"`
	Until     time.Time    `json:"until"`
	Devices   []LoanDevice `json:"devices"`
}

// LoanedDevice is a device of a loan as this company's stock knows it.
type LoanedDevice struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	SourceID    uuid.UUID `json:"source_id"`
	Name        string    `json:"name"`
	Active      bool      `json:"active"`
	Outstanding int       `json:"outstanding"`
	// Note explains what still has to be done here, for example an open return.
	Note string `json:"note,omitempty"`
}

// LentDevice is an own device in a project for a partner company.
type LentDevice struct {
	EquipmentID  uuid.UUID  `json:"equipment_id"`
	TypeID       *uuid.UUID `json:"type_id"`
	Name         string     `json:"name"`
	Unit         string     `json:"unit"`
	Barcode      string     `json:"barcode"`
	RFIDTag      string     `json:"rfid_tag"`
	SerialNumber string     `json:"serial_number"`
	Quantity     int        `json:"quantity"`
	CheckedOut   int        `json:"checked_out"`
	Returned     int        `json:"returned"`
	Damaged      int        `json:"damaged"`
}
