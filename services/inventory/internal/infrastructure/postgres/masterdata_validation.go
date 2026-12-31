package postgres

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type typeSpecifications struct {
	Manufacturer string          `json:"manufacturer,omitempty"`
	Model        string          `json:"model,omitempty"`
	SKUPrefix    string          `json:"sku_prefix,omitempty"`
	Tags         []string        `json:"tags,omitempty"`
	WeightGrams  *int            `json:"weight_grams,omitempty"`
	WidthMM      *int            `json:"width_mm,omitempty"`
	HeightMM     *int            `json:"height_mm,omitempty"`
	DepthMM      *int            `json:"depth_mm,omitempty"`
	CustomFields json.RawMessage `json:"custom_fields,omitempty"`
}

func validText(value string, max int, required bool) bool {
	return len(value) <= max && (!required || strings.TrimSpace(value) != "")
}

func validKind(kind string) bool {
	return kind == domain.KindDevice || kind == domain.KindConsumable
}

func validUnit(unit string) bool {
	return strings.TrimSpace(unit) != "" && utf8.ValidString(unit) && utf8.RuneCountInString(unit) <= 20
}

func validMoney(values ...int64) bool {
	for _, value := range values {
		if value < 0 || value > math.MaxInt32 {
			return false
		}
	}
	return true
}

func validMeasure(value *int) bool {
	return value == nil || (*value >= 0 && int64(*value) <= math.MaxInt32)
}

// noJSON reports a missing value; clients may send an explicit null for an empty field.
func noJSON(raw json.RawMessage) bool {
	return len(raw) == 0 || isJSONNull(raw)
}

func objectJSON(raw json.RawMessage) bool {
	if noJSON(raw) {
		return true
	}
	if len(raw) > 16384 {
		return false
	}
	var value map[string]json.RawMessage
	return json.Unmarshal(raw, &value) == nil && value != nil
}

func validateEquipmentInput(in domain.EquipmentInput) error {
	if !validText(in.Name, 255, true) || !validText(in.Description, 65535, false) || !validText(in.SKU, 100, false) || !validText(in.Barcode, 255, false) || !validText(in.SerialNumber, 255, false) || !validText(in.Manufacturer, 255, false) || !validText(in.Model, 255, false) || !validText(in.ImageURL, 500, false) || !validText(in.Notes, 65535, false) || !validText(in.ShopDescription, 65535, false) {
		return badCommand("Ungültiger Gerätename oder Textfeld")
	}
	// Consumables may be created before the first delivery arrives.
	if in.QuantityTotal < 0 || in.QuantityTotal == 0 && in.Kind != domain.KindConsumable || int64(in.QuantityTotal) > math.MaxInt32 {
		return badCommand("quantity_total muss zwischen 1 und 2147483647 liegen")
	}
	if in.Kind != "" && !validKind(in.Kind) {
		return badCommand("Die Art muss Gerät oder Verbrauchsmaterial sein.")
	}
	if in.Unit != "" && !validUnit(in.Unit) {
		return badCommand("Die Einheit darf höchstens 20 Zeichen lang sein.")
	}
	if !validMeasure(&in.MinimumStock) {
		return badCommand("Der Mindestbestand muss eine ganze Zahl ab 0 sein.")
	}
	if !validMoney(in.RentalPriceDay, in.RentalPriceWeek, in.ReplacementValue, in.PurchasePrice) {
		return badCommand("Preise müssen als Cent zwischen 0 und 2147483647 angegeben werden")
	}
	if !validMeasure(in.WeightGrams) || !validMeasure(in.WidthMM) || !validMeasure(in.HeightMM) || !validMeasure(in.DepthMM) {
		return badCommand("Maße und Gewicht müssen nichtnegative Ganzzahlen sein")
	}
	if !objectJSON(in.CustomFields) {
		return badCommand("custom_fields muss ein JSON-Objekt sein")
	}
	if in.PurchaseDate != nil {
		if _, err := time.Parse("2006-01-02", *in.PurchaseDate); err != nil {
			return badCommand("purchase_date muss YYYY-MM-DD sein")
		}
	}
	if in.CategoryID != nil && *in.CategoryID == uuid.Nil || in.EquipmentTypeID != nil && *in.EquipmentTypeID == uuid.Nil {
		return badCommand("Ungültige Kategorie- oder Typ-ID")
	}
	return nil
}

func validateTypeInput(in domain.TypeInput) (typeSpecifications, error) {
	var specs typeSpecifications
	if !validText(in.Name, 255, true) || !validText(in.Description, 65535, false) {
		return specs, badCommand("Ungültiger Typname oder Beschreibung")
	}
	if !validMoney(in.DefaultRentalPriceDay, in.DefaultRentalPriceWeek, in.DefaultReplacementValue) {
		return specs, badCommand("Typ-Preise müssen als Cent zwischen 0 und 2147483647 angegeben werden")
	}
	if in.CategoryID != nil && *in.CategoryID == uuid.Nil {
		return specs, badCommand("Ungültige Kategorie-ID")
	}
	if noJSON(in.Specifications) {
		return specs, nil
	}
	if len(in.Specifications) > 16384 {
		return specs, badCommand("specifications ist zu groß")
	}
	decoder := json.NewDecoder(bytes.NewReader(in.Specifications))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&specs); err != nil {
		return specs, badCommand("Ungültige Typ-Spezifikationen")
	}
	if !validText(specs.Manufacturer, 255, false) || !validText(specs.Model, 255, false) || !validText(specs.SKUPrefix, 80, false) || !validMeasure(specs.WeightGrams) || !validMeasure(specs.WidthMM) || !validMeasure(specs.HeightMM) || !validMeasure(specs.DepthMM) || !objectJSON(specs.CustomFields) {
		return specs, badCommand("Ungültige Typ-Spezifikationen")
	}
	if len(specs.Tags) > 50 {
		return specs, badCommand("Zu viele Typ-Tags")
	}
	for _, tag := range specs.Tags {
		if !validText(tag, 100, true) {
			return specs, badCommand("Ungültiger Typ-Tag")
		}
	}
	return specs, nil
}

func validateItemBatch(batch domain.ItemBatch) error {
	if batch.Count < 1 || batch.Count > 500 || !validText(batch.NamePrefix, 200, false) {
		return badCommand("count muss 1 bis 500 sein und name_prefix höchstens 200 Bytes haben")
	}
	if batch.StartNumber != nil && (*batch.StartNumber < 1 || int64(*batch.StartNumber)+int64(batch.Count)-1 > math.MaxInt32) {
		return badCommand("Ungültige start_number")
	}
	return nil
}

func expectedTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, badCommand("expected_updated_at ist erforderlich")
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, badCommand("expected_updated_at muss RFC3339Nano sein")
	}
	return at, nil
}
