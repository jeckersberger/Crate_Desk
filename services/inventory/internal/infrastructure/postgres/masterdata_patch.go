package postgres

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func isJSONNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

func patchString(raw json.RawMessage, max int, required bool) (string, error) {
	if isJSONNull(raw) {
		if required {
			return "", badCommand("Pflichtfeld darf nicht null sein")
		}
		return "", nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || !validText(value, max, required) {
		return "", badCommand("Ungültiges Textfeld")
	}
	if required {
		value = strings.TrimSpace(value)
	}
	return value, nil
}

func patchUUID(raw json.RawMessage) (*uuid.UUID, error) {
	if isJSONNull(raw) {
		return nil, nil
	}
	var value uuid.UUID
	if err := json.Unmarshal(raw, &value); err != nil || value == uuid.Nil {
		return nil, badCommand("Ungültige Referenz-ID")
	}
	return &value, nil
}

func patchMoney(raw json.RawMessage) (int64, error) {
	if isJSONNull(raw) {
		return 0, badCommand("Preis darf nicht null sein")
	}
	var value int64
	if err := json.Unmarshal(raw, &value); err != nil || !validMoney(value) {
		return 0, badCommand("Preis muss in Cent zwischen 0 und 2147483647 liegen")
	}
	return value, nil
}

func patchMeasure(raw json.RawMessage) (*int, error) {
	if isJSONNull(raw) {
		return nil, nil
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil || !validMeasure(&value) {
		return nil, badCommand("Maß oder Gewicht muss eine nichtnegative Ganzzahl sein")
	}
	return &value, nil
}

func patchObject(raw json.RawMessage) (json.RawMessage, error) {
	if isJSONNull(raw) {
		return nil, nil
	}
	if !objectJSON(raw) {
		return nil, badCommand("Feld muss ein JSON-Objekt sein")
	}
	return raw, nil
}

func patchDate(raw json.RawMessage) (*time.Time, error) {
	if isJSONNull(raw) {
		return nil, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, badCommand("purchase_date muss YYYY-MM-DD sein")
	}
	date, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, badCommand("purchase_date muss YYYY-MM-DD sein")
	}
	return &date, nil
}

func applyEquipmentChanges(e *domain.Equipment, changes map[string]json.RawMessage) error {
	if len(changes) == 0 {
		return badCommand("changes darf nicht leer sein")
	}
	for key, raw := range changes {
		var err error
		switch key {
		case "name":
			e.Name, err = patchString(raw, 255, true)
		case "description":
			e.Description, err = patchString(raw, 65535, false)
		case "category_id":
			e.CategoryID, err = patchUUID(raw)
		case "equipment_type_id":
			e.EquipmentTypeID, err = patchUUID(raw)
		case "sku":
			e.SKU, err = patchString(raw, 100, false)
		case "barcode":
			if isJSONNull(raw) {
				return badCommand("Barcode darf nicht null sein")
			}
			e.Barcode, err = patchString(raw, 255, false)
			e.Barcode = strings.TrimSpace(e.Barcode)
		case "serial_number":
			e.SerialNumber, err = patchString(raw, 255, false)
		case "rental_price_day":
			e.RentalPriceDay, err = patchMoney(raw)
		case "rental_price_week":
			e.RentalPriceWeek, err = patchMoney(raw)
		case "replacement_value":
			e.ReplacementValue, err = patchMoney(raw)
		case "purchase_price":
			e.PurchasePrice, err = patchMoney(raw)
		case "weight_grams":
			e.WeightGrams, err = patchMeasure(raw)
		case "width_mm":
			e.WidthMM, err = patchMeasure(raw)
		case "height_mm":
			e.HeightMM, err = patchMeasure(raw)
		case "depth_mm":
			e.DepthMM, err = patchMeasure(raw)
		case "purchase_date":
			e.PurchaseDate, err = patchDate(raw)
		case "manufacturer":
			e.Manufacturer, err = patchString(raw, 255, false)
		case "model":
			e.Model, err = patchString(raw, 255, false)
		case "image_url":
			e.ImageURL, err = patchString(raw, 500, false)
		case "custom_fields":
			e.CustomFields, err = patchObject(raw)
		case "notes":
			e.Notes, err = patchString(raw, 65535, false)
		case "kind":
			if json.Unmarshal(raw, &e.Kind) != nil || !validKind(e.Kind) {
				return badCommand("Die Art muss Gerät oder Verbrauchsmaterial sein.")
			}
		case "unit":
			e.Unit, err = patchString(raw, 80, true)
			if err == nil && !validUnit(e.Unit) {
				err = badCommand("Die Einheit darf höchstens 20 Zeichen lang sein.")
			}
		case "minimum_stock":
			minimum := -1
			if json.Unmarshal(raw, &minimum) != nil || !validMeasure(&minimum) {
				return badCommand("Der Mindestbestand muss eine ganze Zahl ab 0 sein.")
			}
			e.MinimumStock = minimum
		case "shop_visible":
			if isJSONNull(raw) || json.Unmarshal(raw, &e.ShopVisible) != nil {
				return badCommand("shop_visible muss true oder false sein")
			}
		case "shop_description":
			e.ShopDescription, err = patchString(raw, 65535, false)
		default:
			return badCommand("Nicht unterstütztes Metadatenfeld: " + key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func applyTypeChanges(et *domain.EquipmentType, changes map[string]json.RawMessage) error {
	if len(changes) == 0 {
		return badCommand("changes darf nicht leer sein")
	}
	specs := map[string]json.RawMessage{}
	if len(et.Specifications) > 0 {
		if err := json.Unmarshal(et.Specifications, &specs); err != nil || specs == nil {
			return conflict("Gespeicherte Typ-Spezifikationen sind ungültig")
		}
	}
	for key, raw := range changes {
		var err error
		switch key {
		case "name":
			et.Name, err = patchString(raw, 255, true)
		case "description":
			et.Description, err = patchString(raw, 65535, false)
		case "category_id":
			et.CategoryID, err = patchUUID(raw)
		case "default_rental_price_day":
			et.DefaultRentalPriceDay, err = patchMoney(raw)
		case "default_rental_price_week":
			et.DefaultRentalPriceWeek, err = patchMoney(raw)
		case "default_replacement_value":
			et.DefaultReplacementValue, err = patchMoney(raw)
		case "manufacturer", "model", "sku_prefix":
			max := 255
			if key == "sku_prefix" {
				max = 80
			}
			if !isJSONNull(raw) {
				_, err = patchString(raw, max, false)
			}
		case "weight_grams", "width_mm", "height_mm", "depth_mm":
			if !isJSONNull(raw) {
				_, err = patchMeasure(raw)
			}
		case "tags":
			if !isJSONNull(raw) {
				var tags []string
				if json.Unmarshal(raw, &tags) != nil || tags == nil || len(tags) > 50 {
					err = badCommand("Ungültige Typ-Tags")
				}
				for _, tag := range tags {
					if !validText(tag, 100, true) {
						err = badCommand("Ungültiger Typ-Tag")
					}
				}
			}
		case "custom_fields":
			if !isJSONNull(raw) {
				_, err = patchObject(raw)
			}
		default:
			return badCommand("Nicht unterstütztes Typ-Metadatenfeld: " + key)
		}
		if err != nil {
			return err
		}
		if key == "manufacturer" || key == "model" || key == "sku_prefix" || key == "tags" || key == "weight_grams" || key == "width_mm" || key == "height_mm" || key == "depth_mm" || key == "custom_fields" {
			if isJSONNull(raw) {
				delete(specs, key)
			} else {
				specs[key] = raw
			}
		}
	}
	encoded, err := json.Marshal(specs)
	if err != nil {
		return err
	}
	et.Specifications = encoded
	return nil
}
