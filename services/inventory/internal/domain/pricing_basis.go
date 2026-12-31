package domain

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// PricedItem ist ein Gerät oder ein Gerätetyp mit seinem eigenen Mietpreis.
type PricedItem struct {
	Name       string
	CategoryID *uuid.UUID
	DayPrice   int64
	WeekPrice  int64
	Unit       string
	// Consumable kostet je Einheit, egal wie lange der Auftrag dauert.
	Consumable bool
}

// PricedType ist ein Gerätetyp mit seinen nutzbaren Stücken.
type PricedType struct {
	Item   PricedItem
	Pieces []uuid.UUID
}

// PricedBundle ist ein Set aus mehreren Gerätetypen.
type PricedBundle struct {
	Name  string
	Parts []BundlePart
}

type BundlePart struct {
	Item     PricedItem // aus dem Gerätetyp
	Quantity int
	Optional bool
}

type PricedCategory struct {
	Name     string
	ParentID *uuid.UUID
}

// PriceBasis enthält alles, was zum Berechnen nötig ist, für einen Mandanten.
// So kommt ein ganzer Beleg mit wenigen Abfragen aus.
type PriceBasis struct {
	Equipment     map[uuid.UUID]PricedItem
	Types         map[uuid.UUID]PricedType
	Bundles       map[uuid.UUID]PricedBundle
	DeviceRules   map[uuid.UUID]*PriceRule // aktive Regeln nach Gerät
	CategoryRules map[uuid.UUID]*PriceRule // aktive Regeln nach Kategorie
	Categories    map[uuid.UUID]PricedCategory
	Factors       []DurationTier // allgemeine Mietfaktoren der Firma
}

// EquipmentPrice berechnet ein Gerät nach der gültigen Preisregel.
func (b *PriceBasis) EquipmentPrice(id uuid.UUID, query PriceQuery) (*PriceResult, error) {
	item, ok := b.Equipment[id]
	if !ok {
		return nil, ErrEquipmentNotFound
	}
	if rule := b.DeviceRules[id]; rule != nil {
		return CalculatePrice(b.ruleSource(rule, item, PriceFromEquipmentRule, "Preisregel für dieses Gerät"), query)
	}
	return b.itemPrice(item, query)
}

// TypePrice berechnet beliebige Stücke eines Gerätetyps. Kosten alle Stücke gleich
// viel, gilt dieser Preis; sonst der Preis, der am Typ steht.
func (b *PriceBasis) TypePrice(id uuid.UUID, query PriceQuery) (*PriceResult, error) {
	kind, ok := b.Types[id]
	if !ok {
		return nil, ErrEquipmentTypeNotFound
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}
	var common *PriceResult
	for _, piece := range kind.Pieces {
		price, err := b.EquipmentPrice(piece, query)
		if err != nil || common != nil && price.UnitPrice != common.UnitPrice {
			return b.itemPrice(kind.Item, query)
		}
		if common == nil {
			common = price
		}
	}
	if common == nil {
		return b.itemPrice(kind.Item, query)
	}
	return common, nil
}

func (b *PriceBasis) itemPrice(item PricedItem, query PriceQuery) (*PriceResult, error) {
	if rule, category := b.categoryRule(item.CategoryID); rule != nil {
		return CalculatePrice(b.ruleSource(rule, item, PriceFromCategoryRule, fmt.Sprintf("Preisregel der Kategorie „%s“", category)), query)
	}
	source := PriceSource{Applied: PriceFromEquipment, Label: "Tages- und Wochenpreis des Geräts", DayPrice: item.DayPrice, WeekPrice: item.WeekPrice, PerPiece: item.Consumable}
	if item.Consumable {
		source.Label = "Preis des Artikels"
	} else if len(b.Factors) > 0 && item.DayPrice > 0 {
		source.Applied, source.Label, source.Tiers = PriceFromCompanyFactors, "Allgemeine Mietfaktoren", b.Factors
	}
	return CalculatePrice(source, query)
}

// categoryRule sucht von der Kategorie des Geräts aus nach oben.
func (b *PriceBasis) categoryRule(id *uuid.UUID) (*PriceRule, string) {
	for seen := map[uuid.UUID]bool{}; id != nil && !seen[*id]; {
		seen[*id] = true // ein Kreis im Kategorienbaum darf nicht endlos laufen
		category := b.Categories[*id]
		if rule := b.CategoryRules[*id]; rule != nil {
			return rule, category.Name
		}
		id = category.ParentID
	}
	return nil, ""
}

// RootCategory nennt die oberste Kategorie, nach der Belege Mietgeräte gliedern.
func (b *PriceBasis) RootCategory(id *uuid.UUID) (name string) {
	for seen := map[uuid.UUID]bool{}; id != nil && !seen[*id]; {
		seen[*id] = true
		category := b.Categories[*id]
		if category.Name != "" {
			name = category.Name
		}
		id = category.ParentID
	}
	return name
}

// Main ist der erste feste Bestandteil; seine Kategorie steht für das ganze Set.
func (b PricedBundle) Main() PricedItem {
	for _, part := range b.Parts {
		if !part.Optional {
			return part.Item
		}
	}
	return PricedItem{}
}

// Contents nennt die festen Bestandteile je Set, eine Zeile je Teil.
func (b PricedBundle) Contents() string {
	var lines []string
	for _, part := range b.Parts {
		if !part.Optional {
			lines = append(lines, fmt.Sprintf("%d × %s", part.Quantity, part.Item.Name))
		}
	}
	return strings.Join(lines, "\n")
}

// RuleSource verbindet eine Regel mit den eigenen Preisen eines Geräts. Nennt
// die Regel einen Tages- oder Wochenpreis, zählen die Preise des Geräts nicht.
func (b *PriceBasis) RuleSource(rule *PriceRule, item PricedItem) PriceSource {
	if rule.CategoryID != nil && rule.EquipmentID == nil {
		return b.ruleSource(rule, item, PriceFromCategoryRule, "Preisregel der Kategorie")
	}
	return b.ruleSource(rule, item, PriceFromEquipmentRule, "Preisregel für dieses Gerät")
}

func (b *PriceBasis) ruleSource(rule *PriceRule, item PricedItem, applied, label string) PriceSource {
	source := PriceSource{
		Applied: applied, Label: label, DayPrice: item.DayPrice, WeekPrice: item.WeekPrice, Tiers: rule.Tiers, PerPiece: item.Consumable,
		QuantityTiers: rule.QuantityTiers, SeasonStart: rule.SeasonStart, SeasonEnd: rule.SeasonEnd, SeasonAdjustBP: rule.SeasonAdjustBP,
	}
	if rule.ID != uuid.Nil {
		source.RuleID = &rule.ID
	}
	if rule.UseCompanyFactors {
		source.Tiers = b.Factors
	}
	if rule.BasePriceDay > 0 || rule.BasePriceWeek != nil {
		source.DayPrice, source.WeekPrice = rule.BasePriceDay, 0
		if rule.BasePriceWeek != nil {
			source.WeekPrice = *rule.BasePriceWeek
		}
	}
	return source
}

// BundlePrice berechnet ein Set als eine Position: Der Einzelpreis ist die
// Summe der Bestandteile, jeder nach seiner eigenen Regel.
func (b *PriceBasis) BundlePrice(id uuid.UUID, query PriceQuery) (*PriceResult, error) {
	bundle, ok := b.Bundles[id]
	if !ok {
		return nil, ErrBundleNotFound
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}
	total := &PriceResult{Days: query.Days, Quantity: query.Quantity, DiscountBP: query.DiscountBP, AppliedRule: PriceFromBundle, Explanation: []string{fmt.Sprintf("Set „%s“: Summe der Bestandteile", bundle.Name)}}
	if query.Counted != "" {
		total.Explanation = append(total.Explanation, query.Counted)
	}
	var optional []string
	priced := false
	for _, part := range bundle.Parts {
		if part.Optional {
			optional = append(optional, part.Item.Name)
			continue
		}
		// Mengenrabatte zählen alle Stücke der Position, nicht nur die eines Sets.
		partQuery := PriceQuery{Start: query.Start, Days: query.Days, Quantity: part.Quantity * query.Quantity}
		price, err := b.itemPrice(part.Item, partQuery)
		if err == ErrNoPricingAvailable {
			return nil, badPrice(fmt.Sprintf("Für „%s“ im Set ist kein Mietpreis hinterlegt. Bitte den Preis von Hand eintragen.", part.Item.Name))
		}
		if err != nil {
			return nil, err
		}
		priced = true
		total.add(price, int64(part.Quantity))
		total.Explanation = append(total.Explanation, fmt.Sprintf("%d × %s: je %s (%s)", part.Quantity, part.Item.Name, germanMoney(price.UnitPrice), strings.Join(price.Explanation[1:], "; ")))
	}
	if !priced {
		return nil, ErrNoPricingAvailable
	}
	if total.UnitPrice > MaxPriceCents {
		return nil, ErrPriceTooHigh
	}
	if len(optional) > 0 {
		total.Explanation = append(total.Explanation, "Nicht enthalten, da optional: "+strings.Join(optional, ", "))
	}
	total.applyDiscount()
	return total, nil
}

func (r *PriceResult) add(part *PriceResult, perSet int64) {
	r.BasePricePerDay += part.BasePricePerDay * perSet
	r.UnitPrice += part.UnitPrice * perSet
	r.SubtotalBase += part.SubtotalBase
	r.TierDiscount += part.TierDiscount
	r.QtyDiscount += part.QtyDiscount
	r.SeasonSurcharge += part.SeasonSurcharge
	r.SeasonDays = max(r.SeasonDays, part.SeasonDays)
}
