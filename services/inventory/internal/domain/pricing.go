package domain

import (
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Mietpreise. Welche Angabe gilt, entscheidet sich in dieser Reihenfolge:
//
//  1. Preisregel des Geräts
//  2. Preisregel der Kategorie; bei Unterkategorien gilt die nächste im Baum
//  3. allgemeine Mietfaktoren der Firma
//  4. Tages- und Wochenpreis des Geräts
//
// Innerhalb einer Regel gilt die höchste erreichte Mietdauer-Staffel, darunter
// der Wochen- und Tagespreis. Danach folgen Mengenrabatt, Saison und zuletzt
// der Kundenrabatt. Beträge sind ganze Cent, Prozente und Faktoren ganze
// Basispunkte (10000 = 100 % = Faktor 1,0). Gerundet wird der Preis je Stück
// einmal am Ende, damit Menge x Einzelpreis auf dem Beleg genau aufgeht.
const (
	PriceBasisPoints  = 10_000
	MaxRentalDays     = 3660
	MaxPriceCents     = 1_000_000_000 // 10 Mio. Euro, Grenze für Belege
	MaxPriceQuantity  = 100_000
	maxPriceTiers     = 50
	maxFactorBP       = 10_000_000 // Faktor 1000
	maxSeasonAdjustBP = 100_000
	maxDurationCents  = MaxPriceCents * MaxRentalDays
)

// Herkunft eines Preises.
const (
	PriceFromEquipmentRule  = "equipment_rule"
	PriceFromCategoryRule   = "category_rule"
	PriceFromCompanyFactors = "company_factors"
	PriceFromEquipment      = "equipment_default"
	PriceFromBundle         = "bundle"
)

var (
	ErrNoPricingAvailable error = apperrors.New("NO_PRICE", "Es ist kein Mietpreis hinterlegt. Bitte den Preis von Hand eintragen.", http.StatusUnprocessableEntity)
	ErrPriceRuleNotFound  error = apperrors.Wrap(apperrors.ErrNotFound, "Diese Preisregel gibt es nicht mehr. Bitte neu laden.")
	ErrPriceRuleExists    error = apperrors.Wrap(apperrors.ErrConflict, "Dafür gibt es bereits eine aktive Preisregel. Bitte die vorhandene Regel ändern.")
	ErrPriceTarget        error = badPrice("Das gewählte Gerät oder die Kategorie gibt es nicht (mehr). Bitte neu auswählen.")
	ErrPriceTooHigh       error = badPrice("Der berechnete Preis ist zu hoch. Bitte Preise, Faktoren und Mietdauer prüfen.")
)

func badPrice(message string) error { return apperrors.Wrap(apperrors.ErrBadRequest, message) }

// TierKind sagt, was der Wert einer Mietdauer-Staffel bedeutet.
type TierKind string

const (
	TierDayPrice TierKind = "day_price" // Preis je Tag für alle Tage
	TierTotal    TierKind = "total"     // fester Preis für den Zeitraum
	TierFactor   TierKind = "factor"    // Faktor auf den Tagespreis
)

// DurationTier gilt ab einer Mietdauer bis zur nächsten Staffel. ExtraPerDay
// kommt bei festem Preis und Faktor für jeden Tag über FromDays hinzu.
type DurationTier struct {
	FromDays    int      `json:"from_days"`
	Kind        TierKind `json:"kind"`
	Value       int64    `json:"value"`                   // Cent, bei Faktor Basispunkte
	ExtraPerDay int64    `json:"extra_per_day,omitempty"` // wie Value
}

// QuantityTier ist ein Rabatt ab einer Stückzahl.
type QuantityTier struct {
	FromQuantity int   `json:"from_quantity"`
	DiscountBP   int64 `json:"discount_bp"`
}

// PriceRule legt den Mietpreis für ein Gerät oder eine Kategorie fest.
type PriceRule struct {
	ID          uuid.UUID  `json:"id"`
	TenantID    uuid.UUID  `json:"tenant_id"`
	EquipmentID *uuid.UUID `json:"equipment_id,omitempty"`
	CategoryID  *uuid.UUID `json:"category_id,omitempty"`
	TargetName  string     `json:"target_name"`
	// BasePriceDay 0 bedeutet: Tages- und Wochenpreis des Geräts verwenden.
	BasePriceDay  int64  `json:"base_price_day"`
	BasePriceWeek *int64 `json:"base_price_week,omitempty"`
	// UseCompanyFactors wendet statt eigener Staffeln die Mietfaktoren der Firma an.
	UseCompanyFactors bool           `json:"use_company_factors"`
	Tiers             []DurationTier `json:"tiers"`
	QuantityTiers     []QuantityTier `json:"quantity_tiers"`
	// Die Saison wiederholt sich jedes Jahr; nur Tag und Monat zählen.
	SeasonStart    *time.Time `json:"season_start,omitempty"`
	SeasonEnd      *time.Time `json:"season_end,omitempty"`
	SeasonAdjustBP int64      `json:"season_adjust_bp"` // Zuschlag, negativ: Nachlass
	IsActive       bool       `json:"is_active"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Validate prüft die Angaben und sortiert die Staffeln.
func (r *PriceRule) Validate() error {
	if (r.EquipmentID == nil) == (r.CategoryID == nil) {
		return badPrice("Bitte entweder ein Gerät oder eine Kategorie für die Preisregel auswählen.")
	}
	return r.ValidatePrices()
}

// ValidatePrices prüft alles außer der Zuordnung, zum Beispiel für die Vorschau.
func (r *PriceRule) ValidatePrices() error {
	if r.BasePriceWeek != nil && *r.BasePriceWeek == 0 {
		r.BasePriceWeek = nil
	}
	if !validPrice(r.BasePriceDay) || r.BasePriceWeek != nil && !validPrice(*r.BasePriceWeek) {
		return badPrice("Tages- und Wochenpreis müssen zwischen 0 und 10.000.000 Euro liegen.")
	}
	if r.UseCompanyFactors && len(r.Tiers) > 0 {
		return badPrice("Bitte entweder eigene Staffeln oder die allgemeinen Mietfaktoren verwenden.")
	}
	var err error
	if r.Tiers, err = checkTiers(r.Tiers); err != nil {
		return err
	}
	if r.QuantityTiers, err = checkQuantityTiers(r.QuantityTiers); err != nil {
		return err
	}
	if (r.SeasonStart == nil) != (r.SeasonEnd == nil) || r.SeasonAdjustBP != 0 && r.SeasonStart == nil {
		return badPrice("Bitte Beginn und Ende der Saison angeben.")
	}
	if r.SeasonAdjustBP < -PriceBasisPoints || r.SeasonAdjustBP > maxSeasonAdjustBP {
		return badPrice("Der Saisonnachlass darf höchstens 100 %, der Saisonzuschlag höchstens 1.000 % betragen.")
	}
	return nil
}

// ValidateFactors prüft die allgemeinen Mietfaktoren der Firma und sortiert sie.
func ValidateFactors(factors []DurationTier) ([]DurationTier, error) {
	for i := range factors {
		if factors[i].Kind == "" {
			factors[i].Kind = TierFactor
		}
		if factors[i].Kind != TierFactor {
			return nil, badPrice("Die allgemeine Tabelle enthält nur Faktoren auf den Tagespreis.")
		}
	}
	return checkTiers(factors)
}

func validPrice(cents int64) bool { return cents >= 0 && cents <= MaxPriceCents }

func checkTiers(tiers []DurationTier) ([]DurationTier, error) {
	if len(tiers) > maxPriceTiers {
		return nil, badPrice("Bitte höchstens 50 Staffeln anlegen.")
	}
	sorted := append([]DurationTier{}, tiers...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].FromDays < sorted[j].FromDays })
	for i, tier := range sorted {
		if tier.FromDays < 1 || tier.FromDays > MaxRentalDays {
			return nil, badPrice("Eine Staffel muss ab einem Tag zwischen 1 und 3.660 gelten.")
		}
		if i > 0 && sorted[i-1].FromDays == tier.FromDays {
			return nil, badPrice("Für dieselbe Mietdauer sind zwei Staffeln eingetragen.")
		}
		switch tier.Kind {
		case TierDayPrice:
			if tier.ExtraPerDay != 0 {
				return nil, badPrice("Ein Preis je Tag braucht keinen Zuschlag für weitere Tage.")
			}
			fallthrough
		case TierTotal:
			if !validPrice(tier.Value) || !validPrice(tier.ExtraPerDay) {
				return nil, badPrice("Preise in den Staffeln müssen zwischen 0 und 10.000.000 Euro liegen.")
			}
		case TierFactor:
			if tier.Value < 1 || tier.Value > maxFactorBP || tier.ExtraPerDay < 0 || tier.ExtraPerDay > maxFactorBP {
				return nil, badPrice("Ein Faktor muss größer als 0 und höchstens 1.000 sein.")
			}
		default:
			return nil, badPrice("Bitte für jede Staffel Preis je Tag, festen Preis oder Faktor auswählen.")
		}
	}
	return sorted, nil
}

func checkQuantityTiers(tiers []QuantityTier) ([]QuantityTier, error) {
	if len(tiers) > maxPriceTiers {
		return nil, badPrice("Bitte höchstens 50 Mengenrabatte anlegen.")
	}
	sorted := append([]QuantityTier{}, tiers...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].FromQuantity < sorted[j].FromQuantity })
	for i, tier := range sorted {
		if tier.FromQuantity < 1 || tier.FromQuantity > MaxPriceQuantity || tier.DiscountBP < 1 || tier.DiscountBP > PriceBasisPoints {
			return nil, badPrice("Ein Mengenrabatt braucht eine Stückzahl ab 1 und einen Rabatt bis 100 %.")
		}
		if i > 0 && sorted[i-1].FromQuantity == tier.FromQuantity {
			return nil, badPrice("Für dieselbe Stückzahl sind zwei Mengenrabatte eingetragen.")
		}
	}
	return sorted, nil
}
