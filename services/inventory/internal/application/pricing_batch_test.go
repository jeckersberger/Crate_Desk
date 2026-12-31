package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func statusOf(err error) int {
	var app *apperrors.AppError
	if errors.As(err, &app) {
		return app.HTTPStatus
	}
	return 0
}

func TestCalculateBatch(t *testing.T) {
	device, noPrice, unknown, bundle, customer := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	repo, equipment := newMockPriceRuleRepo(), newMockEquipmentRepo()
	equipment.equipment[device] = &domain.Equipment{Name: "Box", RentalPriceDay: 1000}
	equipment.equipment[noPrice] = &domain.Equipment{Name: "Alt"}
	repo.bundles = map[uuid.UUID]domain.PricedBundle{bundle: {Name: "Set", Parts: []domain.BundlePart{{Item: domain.PricedItem{Name: "Box", DayPrice: 700}, Quantity: 2}}}}
	svc := newTestPricingService(repo, equipment)
	svc.customers = mockCustomers{discount: 1000}
	line := func(equipmentID, bundleID *uuid.UUID) PriceLineRequest {
		return PriceLineRequest{EquipmentID: equipmentID, BundleID: bundleID, Quantity: 2, StartDate: "2026-03-28", EndDate: "2026-03-30"} // Zeitumstellung
	}
	result, err := svc.CalculateBatch(context.Background(), uuid.New(), "", PriceBatchRequest{CustomerID: &customer, Lines: []PriceLineRequest{line(&device, nil), line(&noPrice, nil), line(&unknown, nil), line(nil, &bundle), line(nil, &unknown)}})
	if err != nil {
		t.Fatal(err)
	}
	if repo.loads != 1 {
		t.Errorf("%d Ladevorgänge für einen Beleg", repo.loads)
	}
	if first := result.Lines[0]; !first.Priced || first.Price.Days != 3 || first.Price.UnitPrice != 3000 || first.Price.TotalNet != 5400 || first.Name != "Box" || result.CustomerDiscountBP != 1000 {
		t.Errorf("Gerät: %+v %+v", first, first.Price)
	}
	if set := result.Lines[3]; !set.Priced || set.Price.UnitPrice != 4200 {
		t.Errorf("Set: %+v", set)
	}
	for i, message := range map[int]string{1: "Es ist kein Mietpreis hinterlegt. Bitte den Preis von Hand eintragen.", 2: "Dieses Gerät gibt es nicht (mehr).", 4: "Dieses Set gibt es nicht (mehr)."} {
		if got := result.Lines[i]; got.Priced || got.Price != nil || got.Message != message {
			t.Errorf("Position %d: %+v", i, got)
		}
	}

	svc.customers = mockCustomers{err: apperrors.ErrNotFound}
	if _, err := svc.CalculateBatch(context.Background(), uuid.New(), "", PriceBatchRequest{CustomerID: &customer, Lines: []PriceLineRequest{line(&device, nil)}}); statusOf(err) != http.StatusNotFound {
		t.Errorf("fremder Kunde: %v", err)
	}
	bad := func(change func(*PriceLineRequest)) []PriceLineRequest {
		wrong := line(&device, nil)
		change(&wrong)
		return []PriceLineRequest{wrong}
	}
	for name, lines := range map[string][]PriceLineRequest{
		"leer": nil, "zu viele": make([]PriceLineRequest, maxPriceLines+1),
		"Gerät und Set":      {line(&device, &bundle)},
		"weder noch":         {line(nil, nil)},
		"ohne Datum":         bad(func(l *PriceLineRequest) { l.StartDate = "" }),
		"Ende vor Beginn":    bad(func(l *PriceLineRequest) { l.EndDate = "2026-03-27" }),
		"länger als 10 J.":   bad(func(l *PriceLineRequest) { l.EndDate = "2046-03-27" }),
		"unmöglicher Tag":    bad(func(l *PriceLineRequest) { l.EndDate = "2026-04-31" }),
		"ohne Menge":         bad(func(l *PriceLineRequest) { l.Quantity = 0 }),
		"Menge unter null":   bad(func(l *PriceLineRequest) { l.Quantity = -1 }),
		"Menge viel zu groß": bad(func(l *PriceLineRequest) { l.Quantity = 1 << 40 }),
	} {
		if _, err := svc.CalculateBatch(context.Background(), uuid.New(), "", PriceBatchRequest{Lines: lines}); statusOf(err) != http.StatusBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPreviewUsesUnsavedValues(t *testing.T) {
	repo := newMockPriceRuleRepo()
	repo.factors = []domain.DurationTier{{FromDays: 1, Kind: domain.TierFactor, Value: 20_000}}
	svc := newTestPricingService(repo, newMockEquipmentRepo())
	request := PricePreviewRequest{DayPrice: 1000, Quantity: 1, StartDate: "2026-01-01", EndDate: "2026-01-02"}
	check := func(name string, applied string, total int64) {
		t.Helper()
		result, err := svc.Preview(context.Background(), uuid.New(), request)
		if err != nil || result.AppliedRule != applied || result.TotalNet != total {
			t.Errorf("%s: %+v %v", name, result, err)
		}
	}
	check("gespeicherte Faktoren", domain.PriceFromCompanyFactors, 2000)
	request.Factors = &[]domain.DurationTier{{FromDays: 2, Value: 15_000}, {FromDays: 1, Value: 10_000}}
	check("neue Faktoren", domain.PriceFromCompanyFactors, 1500)
	category := uuid.New()
	request.Rule = &PriceRuleInput{CategoryID: &category, UseCompanyFactors: true, BasePriceDay: 3000}
	check("Regel mit neuen Faktoren", domain.PriceFromCategoryRule, 4500)
	request.Rule = &PriceRuleInput{Tiers: &[]domain.DurationTier{{FromDays: 1, Kind: domain.TierTotal, Value: 99}}}
	check("Regel ohne Zuordnung", domain.PriceFromEquipmentRule, 99)
	request.DayPrice = -1
	if _, err := svc.Preview(context.Background(), uuid.New(), request); statusOf(err) != http.StatusBadRequest {
		t.Errorf("negativer Tagespreis: %v", err)
	}
}

// Fehlende Felder bleiben, null leert, und neue Staffeln erben nichts von alten.
func TestPriceRuleInputMerge(t *testing.T) {
	device, week := uuid.New(), int64(900)
	rule := &domain.PriceRule{EquipmentID: &device, BasePriceDay: 100, BasePriceWeek: &week, IsActive: true, Tiers: []domain.DurationTier{{FromDays: 2, Kind: domain.TierTotal, Value: 5, ExtraPerDay: 7}}}
	merge := func(body string) {
		t.Helper()
		input := inputFrom(rule)
		if err := json.Unmarshal([]byte(body), &input); err != nil {
			t.Fatal(err)
		}
		if err := input.apply(rule); err != nil {
			t.Fatal(err)
		}
	}
	merge(`{"base_price_day":200}`)
	if rule.BasePriceDay != 200 || *rule.BasePriceWeek != 900 || len(rule.Tiers) != 1 || rule.Tiers[0].ExtraPerDay != 7 || !rule.IsActive {
		t.Errorf("unveränderte Felder verloren: %+v", rule)
	}
	merge(`{"base_price_week":null,"tiers":[{"from_days":3,"kind":"total","value":6}],"is_active":false}`)
	if rule.BasePriceWeek != nil || rule.Tiers[0] != (domain.DurationTier{FromDays: 3, Kind: domain.TierTotal, Value: 6}) || rule.IsActive {
		t.Errorf("Änderung falsch übernommen: %+v", rule)
	}
}
