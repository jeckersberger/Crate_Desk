package domain

import "github.com/google/uuid"

// MaxMatchCodes limits one lookup of codes from a file.
const MaxMatchCodes = 500

// CodeMatch is a device that carries one of the codes looked up.
type CodeMatch struct {
	Code          string    `json:"code"`
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	Barcode       string    `json:"barcode"`
	SerialNumber  string    `json:"serial_number"`
	SKU           string    `json:"sku"`
	QuantityTotal int       `json:"quantity_total"`
}
