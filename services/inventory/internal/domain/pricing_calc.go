package domain

import (
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
)

// PriceSource sind die Angaben, nach denen ein Gerät berechnet wird.
type PriceSource struct {
	Applied   string     // Herkunft, siehe PriceFrom…
	RuleID    *uuid.UUID // Preisregel, wenn eine gilt
	Label     string     // Herkunft in Worten für die Erläuterung
	DayPrice  int64
	WeekPrice int64
	Tiers     []DurationTier
	PerPiece  bool // Verbrauchsmaterial: Preis je Einheit statt je Miettag

	QuantityTiers  []QuantityTier
	SeasonStart    *time.Time
	SeasonEnd      *time.Time
	SeasonAdjustBP int64
}

// PriceQuery beschreibt, was gemietet wird. Der erste Miettag ist Start.
type PriceQuery struct {
	Start      time.Time
	Days       int
	Quantity   int
	DiscountBP int64  // Kundenrabatt
	Counted    string // wie die Miettage gezählt wurden, leer bei ganzen Kalendertagen
}

// Validate hält Mietdauer, Menge und Rabatt in den Grenzen der Berechnung.
func (q PriceQuery) Validate() error {
	switch {
	case q.Days < 1 || q.Days > MaxRentalDays:
		return badPrice("Die Mietdauer muss zwischen 1 und 3.660 Tagen liegen.")
	case q.Quantity < 1 || q.Quantity > MaxPriceQuantity:
		return badPrice("Die Stückzahl muss zwischen 1 und 100.000 liegen.")
	case q.DiscountBP < 0 || q.DiscountBP > PriceBasisPoints:
		return badPrice("Der Rabatt muss zwischen 0 und 100 Prozent liegen.")
	}
	return nil
}

// PriceResult ist der Nettopreis mit allen Zwischenschritten. Es gilt:
// Grundpreis - Staffel - Mengenrabatt + Saison - Kundenrabatt = Gesamt und
// Einzelpreis x Menge - Kundenrabatt = Gesamt.
type PriceResult struct {
	BasePricePerDay  int64      `json:"base_price_per_day"`
	Days             int        `json:"days"`
	Quantity         int        `json:"quantity"`
	UnitPrice        int64      `json:"unit_price"` // je Stück für den ganzen Zeitraum
	SubtotalBase     int64      `json:"subtotal_base"`
	TierDiscount     int64      `json:"tier_discount"` // negativ, wenn die Staffel teurer ist
	QtyDiscount      int64      `json:"qty_discount"`
	SeasonSurcharge  int64      `json:"season_surcharge"` // negativ bei Nachlass
	SeasonDays       int        `json:"season_days"`
	DiscountBP       int64      `json:"discount_bp"`
	CustomerDiscount int64      `json:"customer_discount"`
	TotalNet         int64      `json:"total_net"`
	AppliedRule      string     `json:"applied_rule"`
	RuleID           *uuid.UUID `json:"rule_id,omitempty"`
	Explanation      []string   `json:"explanation" translate:"true"`
}

// CalculatePrice rechnet einen Mietpreis aus und erläutert ihn.
func CalculatePrice(source PriceSource, query PriceQuery) (*PriceResult, error) {
	if err := query.Validate(); err != nil {
		return nil, err
	}
	if source.PerPiece {
		query.Days, query.Counted = 1, ""
		source.Tiers, source.WeekPrice, source.SeasonAdjustBP = nil, 0, 0
	}
	duration, how, err := source.durationPrice(query.Days)
	if err != nil {
		return nil, err
	}
	if source.PerPiece {
		how = germanMoney(source.DayPrice) + " je Einheit, unabhängig von der Mietdauer"
	}
	result := &PriceResult{
		BasePricePerDay: source.DayPrice, Days: query.Days, Quantity: query.Quantity, DiscountBP: query.DiscountBP,
		AppliedRule: source.Applied, RuleID: source.RuleID, Explanation: []string{source.Label, how},
	}
	if query.Counted != "" {
		result.Explanation = append(result.Explanation, query.Counted)
	}
	afterDuration := roundCents(duration)
	if afterDuration > maxDurationCents {
		return nil, ErrPriceTooHigh // Zwischenwerte mal Menge müssen in int64 passen
	}
	base := afterDuration
	if source.DayPrice > 0 {
		base = source.DayPrice * int64(query.Days)
	}

	price := new(big.Rat).Set(duration)
	if tier := quantityTier(source.QuantityTiers, query.Quantity); tier != nil {
		price.Mul(price, share(PriceBasisPoints-tier.DiscountBP, PriceBasisPoints))
		result.Explanation = append(result.Explanation, fmt.Sprintf("Mengenrabatt ab %d Stück: %s", tier.FromQuantity, germanPercent(tier.DiscountBP)))
	}
	afterQuantity := roundCents(price)

	if source.SeasonAdjustBP != 0 && source.SeasonStart != nil && source.SeasonEnd != nil {
		result.SeasonDays = seasonDays(query.Start, query.Days, *source.SeasonStart, *source.SeasonEnd)
	}
	if result.SeasonDays > 0 {
		// Der Zuschlag gilt nur für die Tage, die in der Saison liegen.
		all := int64(PriceBasisPoints) * int64(query.Days)
		price.Mul(price, share(all+source.SeasonAdjustBP*int64(result.SeasonDays), all))
		word, percent := "Saisonzuschlag", source.SeasonAdjustBP
		if percent < 0 {
			word, percent = "Saisonnachlass", -percent
		}
		result.Explanation = append(result.Explanation, fmt.Sprintf("%s %s für %d von %s", word, germanPercent(percent), result.SeasonDays, inDays(query.Days)))
	}
	unit := roundCents(price)
	if unit > MaxPriceCents {
		return nil, ErrPriceTooHigh
	}

	quantity := int64(query.Quantity)
	result.UnitPrice = unit
	result.SubtotalBase = base * quantity
	result.TierDiscount = (base - afterDuration) * quantity
	result.QtyDiscount = (afterDuration - afterQuantity) * quantity
	result.SeasonSurcharge = (unit - afterQuantity) * quantity
	result.applyDiscount()
	return result, nil
}

// applyDiscount zieht den Kundenrabatt von der ganzen Position ab, genau wie
// Angebote und Rechnungen es tun.
func (r *PriceResult) applyDiscount() {
	gross := r.UnitPrice * int64(r.Quantity)
	r.TotalNet = roundCents(new(big.Rat).Mul(new(big.Rat).SetInt64(gross), share(PriceBasisPoints-r.DiscountBP, PriceBasisPoints)))
	r.CustomerDiscount = gross - r.TotalNet
	if r.DiscountBP > 0 {
		r.Explanation = append(r.Explanation, "Kundenrabatt: "+germanPercent(r.DiscountBP))
	}
}

// durationPrice liefert den Preis je Stück für die ganze Mietdauer.
func (s PriceSource) durationPrice(days int) (*big.Rat, string, error) {
	var tier *DurationTier
	for i := range s.Tiers {
		if s.Tiers[i].FromDays <= days {
			tier = &s.Tiers[i] // aufsteigend sortiert, die letzte passende gilt
		}
	}
	if tier == nil {
		return s.plainPrice(days)
	}
	extraDays := int64(days - tier.FromDays)
	switch tier.Kind {
	case TierDayPrice:
		total := tier.Value * int64(days)
		return cents(total), fmt.Sprintf("Staffel ab %s: %s × %s = %s", inDays(tier.FromDays), countDays(days), germanMoney(tier.Value), germanMoney(total)), nil
	case TierTotal:
		total := tier.Value + tier.ExtraPerDay*extraDays
		text := fmt.Sprintf("Fester Preis ab %s: %s", inDays(tier.FromDays), germanMoney(tier.Value))
		if tier.ExtraPerDay > 0 && extraDays > 0 {
			text += fmt.Sprintf(" + %s × %s = %s", furtherDays(extraDays), germanMoney(tier.ExtraPerDay), germanMoney(total))
		}
		return cents(total), text, nil
	default:
		if s.DayPrice <= 0 {
			return s.plainPrice(days)
		}
		factor := tier.Value + tier.ExtraPerDay*extraDays
		total := new(big.Rat).Mul(cents(s.DayPrice), share(factor, PriceBasisPoints))
		text := fmt.Sprintf("Faktor ab %s: ", inDays(tier.FromDays))
		if tier.ExtraPerDay > 0 && extraDays > 0 {
			text += fmt.Sprintf("%s + %s × %s = ", germanFactor(tier.Value), furtherDays(extraDays), germanFactor(tier.ExtraPerDay))
		}
		return total, text + fmt.Sprintf("%s × Tagespreis %s = %s", germanFactor(factor), germanMoney(s.DayPrice), germanMoney(roundCents(total))), nil
	}
}

// plainPrice: volle Wochen zum Wochenpreis, übrige Tage zum Tagespreis, aber
// nie teurer als eine weitere volle Woche.
func (s PriceSource) plainPrice(days int) (*big.Rat, string, error) {
	switch {
	case s.DayPrice <= 0 && s.WeekPrice <= 0:
		return nil, "", ErrNoPricingAvailable
	case s.WeekPrice <= 0:
		total := s.DayPrice * int64(days)
		return cents(total), fmt.Sprintf("%s × %s = %s", countDays(days), germanMoney(s.DayPrice), germanMoney(total)), nil
	}
	weeks, rest := int64(days/7), int64(days%7)
	if rest > 0 && (s.DayPrice <= 0 || rest*s.DayPrice >= s.WeekPrice) {
		total := (weeks + 1) * s.WeekPrice
		return cents(total), fmt.Sprintf("%s zum Wochenpreis: %s × %s = %s", countDays(days), countWeeks(weeks+1), germanMoney(s.WeekPrice), germanMoney(total)), nil
	}
	total := weeks*s.WeekPrice + rest*s.DayPrice
	text := ""
	if weeks > 0 {
		text = fmt.Sprintf("%s × %s", countWeeks(weeks), germanMoney(s.WeekPrice))
	}
	if rest > 0 {
		if weeks > 0 {
			text += " + "
		}
		text += fmt.Sprintf("%s × %s", countDays(int(rest)), germanMoney(s.DayPrice))
	}
	return cents(total), text + " = " + germanMoney(total), nil
}

func quantityTier(tiers []QuantityTier, quantity int) (found *QuantityTier) {
	for i := range tiers {
		if tiers[i].FromQuantity <= quantity {
			found = &tiers[i]
		}
	}
	return found
}

func seasonDays(start time.Time, days int, seasonStart, seasonEnd time.Time) (count int) {
	for day := 0; day < days; day++ {
		if InSeason(start.AddDate(0, 0, day), seasonStart, seasonEnd) {
			count++
		}
	}
	return count
}

// InSeason vergleicht nur Tag und Monat, damit die Saison jedes Jahr gilt.
func InSeason(date, seasonStart, seasonEnd time.Time) bool {
	day := func(t time.Time) int { return int(t.Month())*100 + t.Day() }
	current, start, end := day(date), day(seasonStart), day(seasonEnd)
	if end == 228 {
		end = 229 // „bis Ende Februar“ schließt den Schalttag ein
	}
	if start <= end {
		return current >= start && current <= end
	}
	return current >= start || current <= end // über den Jahreswechsel
}

func cents(value int64) *big.Rat { return new(big.Rat).SetInt64(value) }

func share(part, whole int64) *big.Rat { return big.NewRat(part, whole) }

// roundCents rundet kaufmännisch; Preise sind nie negativ.
func roundCents(value *big.Rat) int64 {
	double := new(big.Int).Mul(value.Num(), big.NewInt(2))
	double.Add(double, value.Denom())
	return double.Quo(double, new(big.Int).Mul(value.Denom(), big.NewInt(2))).Int64()
}
