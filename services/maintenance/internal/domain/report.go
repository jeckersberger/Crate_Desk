package domain

import "github.com/google/uuid"

// RepairCost fasst die im Zeitraum abgeschlossenen Reparaturen eines Geräts zusammen.
type RepairCost struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Repairs     int64     `json:"repairs"`
	Cost        int64     `json:"cost"` // Cent
}
