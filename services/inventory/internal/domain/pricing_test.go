package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func day(text string) time.Time {
	date, err := time.Parse("2006-01-02", text)
	if err != nil {
		panic(err)
	}
	return date
}

func dayOf(text string) *time.Time { date := day(text); return &date }

func factor(from int, value, extra int64) DurationTier {
	return DurationTier{FromDays: from, Kind: TierFactor, Value: value, ExtraPerDay: extra}
}

func TestCalculatePriceDuration(t *testing.T) {
	event := []DurationTier{factor(1, 10_000, 0), factor(2, 15_000, 0), factor(7, 30_000, 2_500)}
	for _, tc := range []struct {
		name   string
		source PriceSource
		days   int
		unit   int64
		how    string
	}{
		{"nur Tagespreis", PriceSource{DayPrice: 4550}, 3, 13650, "3 Tage × 45,50 € = 136,50 €"},
		{"Woche noch nicht günstiger", PriceSource{DayPrice: 5000, WeekPrice: 20000}, 3, 15000, "3 Tage × 50,00 € = 150,00 €"},
		{"übrige Tage höchstens eine Woche", PriceSource{DayPrice: 5000, WeekPrice: 20000}, 5, 20000, "5 Tage zum Wochenpreis: 1 Woche × 200,00 € = 200,00 €"},
		{"volle Woche", PriceSource{DayPrice: 5000, WeekPrice: 20000}, 7, 20000, "1 Woche × 200,00 € = 200,00 €"},
		{"Woche und Tage", PriceSource{DayPrice: 5000, WeekPrice: 20000}, 9, 30000, "1 Woche × 200,00 € + 2 Tage × 50,00 € = 300,00 €"},
		{"zweite Woche gedeckelt", PriceSource{DayPrice: 5000, WeekPrice: 20000}, 12, 40000, "12 Tage zum Wochenpreis: 2 Wochen × 200,00 € = 400,00 €"},
		{"teurer Wochenpreis gilt für volle Wochen", PriceSource{DayPrice: 1000, WeekPrice: 9000}, 8, 10000, "1 Woche × 90,00 € + 1 Tag × 10,00 € = 100,00 €"},
		{"nur Wochenpreis", PriceSource{WeekPrice: 20000}, 1, 20000, "1 Tag zum Wochenpreis: 1 Woche × 200,00 € = 200,00 €"},
		{"Faktor erster Tag", PriceSource{DayPrice: 3333, Tiers: event}, 1, 3333, "Faktor ab 1 Tag: 1,0 × Tagespreis 33,33 € = 33,33 €"},
		{"Faktor rundet einmal auf", PriceSource{DayPrice: 3333, Tiers: event}, 2, 5000, "Faktor ab 2 Tagen: 1,5 × Tagespreis 33,33 € = 50,00 €"},
		{"Faktor gilt bis zur nächsten Staffel", PriceSource{DayPrice: 10000, Tiers: event}, 6, 15000, "Faktor ab 2 Tagen: 1,5 × Tagespreis 100,00 € = 150,00 €"},
		{"Faktor geht vor Wochenpreis", PriceSource{DayPrice: 10000, WeekPrice: 1, Tiers: event}, 7, 30000, "Faktor ab 7 Tagen: 3,0 × Tagespreis 100,00 € = 300,00 €"},
		{"Faktor mit weiteren Tagen", PriceSource{DayPrice: 10000, Tiers: event}, 9, 35000, "Faktor ab 7 Tagen: 3,0 + 2 weitere Tage × 0,25 = 3,5 × Tagespreis 100,00 € = 350,00 €"},
		{"Faktor ohne Tagespreis: Wochenpreis", PriceSource{WeekPrice: 8000, Tiers: event}, 2, 8000, "2 Tage zum Wochenpreis: 1 Woche × 80,00 € = 80,00 €"},
		{"Preis je Tag ab Staffel für alle Tage", PriceSource{DayPrice: 5000, Tiers: []DurationTier{{FromDays: 3, Kind: TierDayPrice, Value: 4000}}}, 4, 16000, "Staffel ab 3 Tagen: 4 Tage × 40,00 € = 160,00 €"},
		{"unter der ersten Staffel", PriceSource{DayPrice: 5000, Tiers: []DurationTier{{FromDays: 3, Kind: TierDayPrice, Value: 4000}}}, 2, 10000, "2 Tage × 50,00 € = 100,00 €"},
		{"fester Preis", PriceSource{DayPrice: 5000, Tiers: []DurationTier{{FromDays: 3, Kind: TierTotal, Value: 9900}}}, 5, 9900, "Fester Preis ab 3 Tagen: 99,00 €"},
		{"fester Preis und weiterer Tag", PriceSource{Tiers: []DurationTier{{FromDays: 3, Kind: TierTotal, Value: 9900, ExtraPerDay: 1050}}}, 4, 10950, "Fester Preis ab 3 Tagen: 99,00 € + 1 weiterer Tag × 10,50 € = 109,50 €"},
		{"gemischte Staffeln", PriceSource{DayPrice: 5000, Tiers: []DurationTier{factor(2, 18_000, 0), {FromDays: 4, Kind: TierTotal, Value: 12000}, {FromDays: 30, Kind: TierDayPrice, Value: 250000}}}, 30, 7500000, "Staffel ab 30 Tagen: 30 Tage × 2.500,00 € = 75.000,00 €"},
		{"kostenlos als Festpreis", PriceSource{DayPrice: 5000, Tiers: []DurationTier{{FromDays: 1, Kind: TierTotal}}}, 1, 0, "Fester Preis ab 1 Tag: 0,00 €"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := CalculatePrice(tc.source, PriceQuery{Start: day("2026-05-01"), Days: tc.days, Quantity: 1})
			if err != nil {
				t.Fatal(err)
			}
			if result.UnitPrice != tc.unit || result.TotalNet != tc.unit || result.Explanation[1] != tc.how {
				t.Fatalf("got %d %q, want %d %q", result.UnitPrice, result.Explanation[1], tc.unit, tc.how)
			}
		})
	}
	if _, err := CalculatePrice(PriceSource{Tiers: event}, PriceQuery{Days: 1, Quantity: 1}); !errors.Is(err, ErrNoPricingAvailable) {
		t.Errorf("Faktor ohne jeden Preis: %v", err)
	}
}

func TestCalculatePriceDiscountsAndSeason(t *testing.T) {
	source := PriceSource{
		Label: "Regel", DayPrice: 3333, QuantityTiers: []QuantityTier{{5, 1000}, {10, 2050}},
		SeasonStart: dayOf("2020-06-01"), SeasonEnd: dayOf("2020-08-31"), SeasonAdjustBP: 2000,
	}
	for _, tc := range []struct {
		name                      string
		start                     string
		days, quantity            int
		adjust, discount          int64
		unit, total               int64
		seasonDays                int
		explained                 string
		quantityOff, seasonAmount int64
	}{
		{"ohne alles", "2026-05-01", 1, 4, 2000, 0, 3333, 13332, 0, "", 0, 0},
		{"Mengenrabatt genau ab Grenze", "2026-05-01", 1, 5, 2000, 0, 3000, 15000, 0, "Mengenrabatt ab 5 Stück: 10 %", 1665, 0},
		{"höchster Mengenrabatt", "2026-05-01", 1, 10, 2000, 0, 2650, 26500, 0, "Mengenrabatt ab 10 Stück: 20,5 %", 6830, 0},
		{"ganz in der Saison", "2026-06-01", 2, 1, 2000, 0, 7999, 7999, 2, "Saisonzuschlag 20 % für 2 von 2 Tagen", 0, 1333},
		{"teilweise in der Saison", "2026-05-31", 3, 1, 2000, 0, 11332, 11332, 2, "Saisonzuschlag 20 % für 2 von 3 Tagen", 0, 1333},
		{"letzter Saisontag zählt", "2026-08-31", 2, 1, 2000, 0, 7333, 7333, 1, "Saisonzuschlag 20 % für 1 von 2 Tagen", 0, 667},
		{"Nachlass in der Saison", "2026-07-01", 1, 1, -1500, 0, 2833, 2833, 1, "Saisonnachlass 15 % für 1 von 1 Tag", 0, -500},
		{"Kundenrabatt auf die Position", "2026-05-01", 1, 3, 2000, 333, 3333, 9666, 0, "Kundenrabatt: 3,33 %", 0, 0},
		{"Kundenrabatt 100 %", "2026-05-01", 1, 1, 2000, 10000, 3333, 0, 0, "Kundenrabatt: 100 %", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := source
			source.SeasonAdjustBP = tc.adjust
			result, err := CalculatePrice(source, PriceQuery{Start: day(tc.start), Days: tc.days, Quantity: tc.quantity, DiscountBP: tc.discount})
			if err != nil {
				t.Fatal(err)
			}
			if result.UnitPrice != tc.unit || result.TotalNet != tc.total || result.SeasonDays != tc.seasonDays || result.QtyDiscount != tc.quantityOff || result.SeasonSurcharge != tc.seasonAmount {
				t.Errorf("%+v", result)
			}
			if !strings.HasSuffix(strings.Join(result.Explanation, "|"), tc.explained) {
				t.Errorf("Erläuterung %q", result.Explanation)
			}
			checkSum(t, result)
		})
	}
}

// checkSum: Die Zwischenschritte müssen auf den Cent aufgehen.
func checkSum(t *testing.T, r *PriceResult) {
	t.Helper()
	if r.SubtotalBase-r.TierDiscount-r.QtyDiscount+r.SeasonSurcharge-r.CustomerDiscount != r.TotalNet || r.UnitPrice*int64(r.Quantity)-r.CustomerDiscount != r.TotalNet {
		t.Errorf("Zwischenschritte gehen nicht auf: %+v", r)
	}
}

func TestCalculatePriceStepsAlwaysAddUp(t *testing.T) {
	tiers := []DurationTier{factor(2, 12_345, 777), {FromDays: 5, Kind: TierTotal, Value: 7777, ExtraPerDay: 333}, {FromDays: 20, Kind: TierDayPrice, Value: 9999}}
	source := PriceSource{DayPrice: 1237, WeekPrice: 5011, Tiers: tiers, QuantityTiers: []QuantityTier{{3, 777}}, SeasonStart: dayOf("2020-11-15"), SeasonEnd: dayOf("2020-02-28"), SeasonAdjustBP: -1234}
	for days := 1; days < 40; days++ {
		for quantity := 1; quantity < 6; quantity++ {
			result, err := CalculatePrice(source, PriceQuery{Start: day("2026-11-01"), Days: days, Quantity: quantity, DiscountBP: 1111})
			if err != nil {
				t.Fatal(err)
			}
			checkSum(t, result)
		}
	}
}

func TestCalculatePriceLimits(t *testing.T) {
	largest := PriceSource{DayPrice: MaxPriceCents, Tiers: []DurationTier{factor(1, maxFactorBP, maxFactorBP)}}
	for name, tc := range map[string]struct {
		source PriceSource
		query  PriceQuery
	}{
		"Überlauf Faktor":      {largest, PriceQuery{Days: MaxRentalDays, Quantity: MaxPriceQuantity}},
		"Einzelpreis zu hoch":  {PriceSource{DayPrice: MaxPriceCents}, PriceQuery{Days: 2, Quantity: 1}},
		"kein Tag":             {PriceSource{DayPrice: 1}, PriceQuery{Quantity: 1}},
		"zu viele Tage":        {PriceSource{DayPrice: 1}, PriceQuery{Days: MaxRentalDays + 1, Quantity: 1}},
		"keine Stückzahl":      {PriceSource{DayPrice: 1}, PriceQuery{Days: 1}},
		"zu viele Stück":       {PriceSource{DayPrice: 1}, PriceQuery{Days: 1, Quantity: MaxPriceQuantity + 1}},
		"Rabatt über 100 %":    {PriceSource{DayPrice: 1}, PriceQuery{Days: 1, Quantity: 1, DiscountBP: 10_001}},
		"Rabatt unter 0":       {PriceSource{DayPrice: 1}, PriceQuery{Days: 1, Quantity: 1, DiscountBP: -1}},
		"kein Preis vorhanden": {PriceSource{}, PriceQuery{Days: 1, Quantity: 1}},
	} {
		if result, err := CalculatePrice(tc.source, tc.query); err == nil {
			t.Errorf("%s: %+v", name, result)
		}
	}
	result, err := CalculatePrice(PriceSource{DayPrice: MaxPriceCents}, PriceQuery{Days: 1, Quantity: MaxPriceQuantity})
	if err != nil || result.TotalNet != MaxPriceCents*MaxPriceQuantity {
		t.Errorf("größter erlaubter Preis: %+v %v", result, err)
	}
}

func TestInSeasonLeapDay(t *testing.T) {
	if !InSeason(day("2028-02-29"), day("2026-11-01"), day("2027-02-28")) {
		t.Error("Der Schalttag gehört zu einer Saison bis Ende Februar")
	}
	if InSeason(day("2028-03-01"), day("2026-11-01"), day("2027-02-28")) {
		t.Error("Im März ist die Saison vorbei")
	}
}

func TestPricePrecedence(t *testing.T) {
	device, plain, bare, root, child, loop := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	week := int64(9000)
	basis := PriceBasis{
		Equipment: map[uuid.UUID]PricedItem{
			device: {CategoryID: &child, DayPrice: 1000}, plain: {CategoryID: &loop, DayPrice: 1000}, bare: {WeekPrice: 500},
		},
		Categories:    map[uuid.UUID]PricedCategory{root: {Name: "Ton"}, child: {Name: "Lautsprecher", ParentID: &root}, loop: {Name: "Kreis", ParentID: &loop}},
		DeviceRules:   map[uuid.UUID]*PriceRule{device: {ID: uuid.New(), EquipmentID: &device, BasePriceWeek: &week}},
		CategoryRules: map[uuid.UUID]*PriceRule{child: {ID: uuid.New(), CategoryID: &child, BasePriceDay: 700}, root: {ID: uuid.New(), CategoryID: &root, UseCompanyFactors: true}},
		Factors:       []DurationTier{factor(1, 20_000, 0)},
	}
	check := func(step string, id uuid.UUID, applied, label string, unit int64) {
		t.Helper()
		result, err := basis.EquipmentPrice(id, PriceQuery{Days: 1, Quantity: 1})
		if err != nil || result.AppliedRule != applied || result.Explanation[0] != label || result.UnitPrice != unit {
			t.Errorf("%s: %+v %v", step, result, err)
		}
		if (applied == PriceFromEquipmentRule || applied == PriceFromCategoryRule) != (result != nil && result.RuleID != nil) {
			t.Errorf("%s: Regel nicht genannt", step)
		}
	}
	// Die Regel nennt nur einen Wochenpreis: Der Tagespreis des Geräts zählt dann nicht mehr.
	check("Geräteregel", device, PriceFromEquipmentRule, "Preisregel für dieses Gerät", 9000)
	delete(basis.DeviceRules, device)
	check("nächste Kategorie", device, PriceFromCategoryRule, "Preisregel der Kategorie „Lautsprecher“", 700)
	delete(basis.CategoryRules, child)
	check("Oberkategorie mit Firmenfaktoren", device, PriceFromCategoryRule, "Preisregel der Kategorie „Ton“", 2000)
	delete(basis.CategoryRules, root)
	check("Firmenfaktoren", device, PriceFromCompanyFactors, "Allgemeine Mietfaktoren", 2000)
	check("Kreis im Kategorienbaum", plain, PriceFromCompanyFactors, "Allgemeine Mietfaktoren", 2000)
	check("Faktoren brauchen Tagespreis", bare, PriceFromEquipment, "Tages- und Wochenpreis des Geräts", 500)
	basis.Factors = nil
	check("Gerätepreis", device, PriceFromEquipment, "Tages- und Wochenpreis des Geräts", 1000)
	if _, err := basis.EquipmentPrice(uuid.New(), PriceQuery{Days: 1, Quantity: 1}); !errors.Is(err, ErrEquipmentNotFound) {
		t.Errorf("unbekanntes Gerät: %v", err)
	}
}

func TestConsumablesCostTheSameForAnyDuration(t *testing.T) {
	tape, ruled, category, set := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	basis := PriceBasis{
		Equipment:     map[uuid.UUID]PricedItem{tape: {DayPrice: 990, WeekPrice: 100, Consumable: true}, ruled: {DayPrice: 990, CategoryID: &category, Consumable: true}},
		Categories:    map[uuid.UUID]PricedCategory{category: {Name: "Tape"}},
		CategoryRules: map[uuid.UUID]*PriceRule{category: {CategoryID: &category, BasePriceDay: 800, Tiers: []DurationTier{factor(1, 30_000, 0)}, QuantityTiers: []QuantityTier{{10, 5000}}}},
		Factors:       []DurationTier{factor(1, 20_000, 0)},
		Bundles:       map[uuid.UUID]PricedBundle{set: {Parts: []BundlePart{{PricedItem{Name: "Box", DayPrice: 1000}, 1, false}, {PricedItem{Name: "Tape", DayPrice: 990, Consumable: true}, 2, false}}}},
	}
	for _, days := range []int{1, 3, 30} {
		result, err := basis.EquipmentPrice(tape, PriceQuery{Days: days, Quantity: 3, Counted: "gezählt"})
		if err != nil || result.UnitPrice != 990 || result.TotalNet != 2970 || strings.Join(result.Explanation, "|") != "Preis des Artikels|9,90 € je Einheit, unabhängig von der Mietdauer" {
			t.Fatalf("%d Tage: %+v %v", days, result, err)
		}
		checkSum(t, result)
		if result, err = basis.EquipmentPrice(ruled, PriceQuery{Days: days, Quantity: 10}); err != nil || result.UnitPrice != 400 {
			t.Fatalf("Mengenrabatt bei %d Tagen: %+v %v", days, result, err)
		}
	}
	if result, err := basis.BundlePrice(set, PriceQuery{Days: 3, Quantity: 1}); err != nil || result.UnitPrice != 2000+2*990 {
		t.Errorf("Set: %+v %v", result, err)
	}
	if _, err := basis.EquipmentPrice(uuid.New(), PriceQuery{Days: 1, Quantity: 1}); err == nil {
		t.Error("unbekannter Artikel")
	}
	basis.Equipment[tape] = PricedItem{WeekPrice: 500, Consumable: true}
	if _, err := basis.EquipmentPrice(tape, PriceQuery{Days: 7, Quantity: 1}); !errors.Is(err, ErrNoPricingAvailable) {
		t.Errorf("ohne Preis: %v", err)
	}
}

func TestDocumentsGroupByRootCategory(t *testing.T) {
	root, child, loop := uuid.New(), uuid.New(), uuid.New()
	basis := PriceBasis{Categories: map[uuid.UUID]PricedCategory{root: {Name: "Tontechnik"}, child: {Name: "Lautsprecher", ParentID: &root}, loop: {Name: "Kreis", ParentID: &loop}}}
	unknown := uuid.New()
	for want, id := range map[string]*uuid.UUID{"Tontechnik": &child, "Kreis": &loop, "": &unknown} {
		if got := basis.RootCategory(id); got != want {
			t.Errorf("%q statt %q", got, want)
		}
	}
	bundle := PricedBundle{Parts: []BundlePart{{PricedItem{Name: "Koffer"}, 1, true}, {PricedItem{Name: "Box", CategoryID: &child}, 2, false}, {PricedItem{Name: "Kabel"}, 4, false}}}
	if bundle.Contents() != "2 × Box\n4 × Kabel" || bundle.Main().Name != "Box" {
		t.Errorf("%q %q", bundle.Contents(), bundle.Main().Name)
	}
}

func TestBundlePrice(t *testing.T) {
	category, id := uuid.New(), uuid.New()
	basis := PriceBasis{
		Categories:    map[uuid.UUID]PricedCategory{category: {Name: "Kabel"}},
		CategoryRules: map[uuid.UUID]*PriceRule{category: {CategoryID: &category, QuantityTiers: []QuantityTier{{8, 5000}}}},
		Bundles: map[uuid.UUID]PricedBundle{id: {Name: "PA klein", Parts: []BundlePart{
			{PricedItem{Name: "Box", DayPrice: 5000}, 2, false}, {PricedItem{Name: "Kabel", CategoryID: &category, DayPrice: 201}, 4, false}, {PricedItem{Name: "Licht", DayPrice: 9900}, 1, true},
		}}},
	}
	for _, tc := range []struct {
		quantity    int
		unit, total int64
	}{{1, 10804, 9724}, {2, 10404, 18727}} { // ab 2 Sets sind es 8 Kabel: halber Preis
		result, err := basis.BundlePrice(id, PriceQuery{Days: 1, Quantity: tc.quantity, DiscountBP: 1000})
		if err != nil || result.UnitPrice != tc.unit || result.TotalNet != tc.total || result.AppliedRule != PriceFromBundle {
			t.Fatalf("%d Sets: %+v %v", tc.quantity, result, err)
		}
		checkSum(t, result)
		if text := strings.Join(result.Explanation, "|"); !strings.Contains(text, "Set „PA klein“") || !strings.Contains(text, "2 × Box: je 50,00 €") || !strings.Contains(text, "Nicht enthalten, da optional: Licht") {
			t.Errorf("Erläuterung %q", text)
		}
	}
	if _, err := basis.BundlePrice(id, PriceQuery{Days: 1, Quantity: MaxPriceQuantity}); err == nil {
		t.Error("zu viele Einzelteile angenommen")
	}
	basis.Bundles[id] = PricedBundle{Parts: []BundlePart{{PricedItem{Name: "Box", DayPrice: 1}, 1, false}, {PricedItem{Name: "Stativ"}, 1, false}}}
	if _, err := basis.BundlePrice(id, PriceQuery{Days: 1, Quantity: 1}); err == nil || !strings.Contains(err.Error(), "Stativ") {
		t.Errorf("fehlender Preis eines Bestandteils: %v", err)
	}
	basis.Bundles[id] = PricedBundle{}
	if _, err := basis.BundlePrice(id, PriceQuery{Days: 1, Quantity: 1}); !errors.Is(err, ErrNoPricingAvailable) {
		t.Errorf("leeres Set: %v", err)
	}
}

func TestPriceRuleValidate(t *testing.T) {
	id := uuid.New()
	week, zero := int64(-1), int64(0)
	many := make([]DurationTier, maxPriceTiers+1)
	for name, rule := range map[string]PriceRule{
		"ohne Zuordnung":           {},
		"Gerät und Kategorie":      {EquipmentID: &id, CategoryID: &id},
		"negativer Tagespreis":     {EquipmentID: &id, BasePriceDay: -1},
		"negativer Wochenpreis":    {EquipmentID: &id, BasePriceWeek: &week},
		"zu hoher Preis":           {EquipmentID: &id, BasePriceDay: MaxPriceCents + 1},
		"Staffeln und Faktoren":    {EquipmentID: &id, UseCompanyFactors: true, Tiers: []DurationTier{factor(1, 1, 0)}},
		"zu viele Staffeln":        {EquipmentID: &id, Tiers: many},
		"Staffel ab Tag 0":         {EquipmentID: &id, Tiers: []DurationTier{factor(0, 1, 0)}},
		"doppelte Staffel":         {EquipmentID: &id, Tiers: []DurationTier{factor(2, 1, 0), factor(3, 1, 0), factor(2, 5, 0)}},
		"Faktor 0":                 {EquipmentID: &id, Tiers: []DurationTier{factor(1, 0, 0)}},
		"Faktor zu groß":           {EquipmentID: &id, Tiers: []DurationTier{factor(1, maxFactorBP+1, 0)}},
		"negativer weiterer Tag":   {EquipmentID: &id, Tiers: []DurationTier{factor(1, 1, -1)}},
		"unbekannte Art":           {EquipmentID: &id, Tiers: []DurationTier{{FromDays: 1, Kind: "x", Value: 1}}},
		"Tagespreis mit Zuschlag":  {EquipmentID: &id, Tiers: []DurationTier{{FromDays: 1, Kind: TierDayPrice, Value: 1, ExtraPerDay: 1}}},
		"negativer Festpreis":      {EquipmentID: &id, Tiers: []DurationTier{{FromDays: 1, Kind: TierTotal, Value: -1}}},
		"Mengenrabatt 0 %":         {EquipmentID: &id, QuantityTiers: []QuantityTier{{1, 0}}},
		"Mengenrabatt über 100 %":  {EquipmentID: &id, QuantityTiers: []QuantityTier{{1, 10_001}}},
		"doppelter Mengenrabatt":   {EquipmentID: &id, QuantityTiers: []QuantityTier{{2, 1}, {2, 2}}},
		"Saison ohne Ende":         {EquipmentID: &id, SeasonStart: dayOf("2026-01-01")},
		"Saison ohne Daten":        {EquipmentID: &id, SeasonAdjustBP: 100},
		"Saisonnachlass über 100%": {EquipmentID: &id, SeasonStart: dayOf("2026-01-01"), SeasonEnd: dayOf("2026-02-01"), SeasonAdjustBP: -10_001},
	} {
		if rule.Validate() == nil {
			t.Errorf("%s wurde angenommen", name)
		}
	}
	rule := PriceRule{CategoryID: &id, BasePriceWeek: &zero, Tiers: []DurationTier{factor(7, 30_000, 0), factor(2, 15_000, 0)}, QuantityTiers: []QuantityTier{{9, 2}, {3, 1}}}
	if err := rule.Validate(); err != nil {
		t.Fatal(err)
	}
	if rule.BasePriceWeek != nil || rule.Tiers[0].FromDays != 2 || !reflect.DeepEqual(rule.QuantityTiers, []QuantityTier{{3, 1}, {9, 2}}) {
		t.Errorf("nicht aufgeräumt: %+v", rule)
	}
	if factors, err := ValidateFactors([]DurationTier{{FromDays: 1, Value: 10_000}}); err != nil || factors[0].Kind != TierFactor {
		t.Errorf("Faktoren ohne Art: %+v %v", factors, err)
	}
	if _, err := ValidateFactors([]DurationTier{{FromDays: 1, Kind: TierTotal, Value: 1}}); err == nil {
		t.Error("Festpreis in der allgemeinen Tabelle angenommen")
	}
}
