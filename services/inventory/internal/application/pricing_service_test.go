package application

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockPriceRuleRepo struct {
	byEquipment map[uuid.UUID]*domain.PriceRule
	byCategory  map[uuid.UUID]*domain.PriceRule
	bundles     map[uuid.UUID]domain.PricedBundle
	equipment   *mockEquipmentRepo
	factors     []domain.DurationTier
	loads       int
	billingDay  string
}

func newMockPriceRuleRepo() *mockPriceRuleRepo {
	return &mockPriceRuleRepo{
		byEquipment: make(map[uuid.UUID]*domain.PriceRule),
		byCategory:  make(map[uuid.UUID]*domain.PriceRule),
	}
}

func (m *mockPriceRuleRepo) Create(_ context.Context, _ *domain.PriceRule) error { return nil }
func (m *mockPriceRuleRepo) GetByID(_ context.Context, _ uuid.UUID, _ uuid.UUID) (*domain.PriceRule, error) {
	return nil, domain.ErrPriceRuleNotFound
}
func (m *mockPriceRuleRepo) List(_ context.Context, _ uuid.UUID, _ domain.PriceRuleFilter) ([]*domain.PriceRule, int64, error) {
	return nil, 0, nil
}
func (m *mockPriceRuleRepo) Update(_ context.Context, _ *domain.PriceRule) error { return nil }
func (m *mockPriceRuleRepo) Delete(_ context.Context, _ uuid.UUID, _ uuid.UUID) error {
	return nil
}
func (m *mockPriceRuleRepo) Factors(_ context.Context, _ uuid.UUID) ([]domain.DurationTier, error) {
	return m.factors, nil
}
func (m *mockPriceRuleRepo) BillingDay(context.Context, uuid.UUID) (string, error) {
	if m.billingDay == "" {
		return rental.BillingCalendar, nil
	}
	return m.billingDay, nil
}

func (m *mockPriceRuleRepo) SaveBillingDay(_ context.Context, _, _ uuid.UUID, mode string) error {
	m.billingDay = mode
	return nil
}

func (m *mockPriceRuleRepo) SaveFactors(_ context.Context, _ uuid.UUID, _ uuid.UUID, factors []domain.DurationTier) error {
	m.factors = factors
	return nil
}
func (m *mockPriceRuleRepo) LoadTypes(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]domain.PricedType, error) {
	return nil, nil
}

func (m *mockPriceRuleRepo) LoadBasis(_ context.Context, _ uuid.UUID, equipmentIDs []uuid.UUID, _ []uuid.UUID) (*domain.PriceBasis, error) {
	m.loads++
	basis := &domain.PriceBasis{Equipment: map[uuid.UUID]domain.PricedItem{}, DeviceRules: m.byEquipment, CategoryRules: m.byCategory, Factors: m.factors, Bundles: m.bundles}
	for _, id := range equipmentIDs {
		if item := m.equipment.equipment[id]; item != nil {
			basis.Equipment[id] = domain.PricedItem{Name: item.Name, CategoryID: item.CategoryID, DayPrice: item.RentalPriceDay, WeekPrice: item.RentalPriceWeek}
		} else if m.byEquipment[id] != nil {
			basis.Equipment[id] = domain.PricedItem{}
		}
	}
	return basis, nil
}

type mockCustomers struct {
	discount int64
	err      error
}

func (m mockCustomers) CustomerDiscount(context.Context, string, uuid.UUID, uuid.UUID) (int64, error) {
	return m.discount, m.err
}

type mockEquipmentRepo struct {
	equipment map[uuid.UUID]*domain.Equipment
}

func newMockEquipmentRepo() *mockEquipmentRepo {
	return &mockEquipmentRepo{equipment: make(map[uuid.UUID]*domain.Equipment)}
}

// ---------------------------------------------------------------------------
// Helper to build a PricingService with mocks
// ---------------------------------------------------------------------------

func newTestPricingService(priceRuleRepo *mockPriceRuleRepo, equipmentRepo *mockEquipmentRepo) *PricingService {
	priceRuleRepo.equipment = equipmentRepo
	return NewPricingService(priceRuleRepo, mockCustomers{}, noopLogger())
}

func noopLogger() zerolog.Logger {
	return zerolog.Nop()
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestCalculate_BasePrice(t *testing.T) {
	eqID := uuid.New()
	tenantID := uuid.New()

	priceRepo := newMockPriceRuleRepo()
	priceRepo.byEquipment[eqID] = &domain.PriceRule{
		BasePriceDay: 5000, // 50.00 EUR per day
		IsActive:     true,
	}

	svc := newTestPricingService(priceRepo, newMockEquipmentRepo())

	result, err := svc.Calculate(context.Background(), tenantID, PriceCalculationRequest{
		EquipmentID: eqID,
		Days:        3,
		Quantity:    1,
	})
	if err != nil {
		t.Fatalf("Calculate() error: %v", err)
	}

	// 3 days * 5000 cents * 1 quantity = 15000 cents
	wantTotal := int64(15000)
	if result.TotalNet != wantTotal {
		t.Errorf("TotalNet = %d, want %d", result.TotalNet, wantTotal)
	}
	if result.SubtotalBase != wantTotal {
		t.Errorf("SubtotalBase = %d, want %d", result.SubtotalBase, wantTotal)
	}
	if result.TierDiscount != 0 {
		t.Errorf("TierDiscount = %d, want 0", result.TierDiscount)
	}
}

func TestCalculate_TierPricing(t *testing.T) {
	eqID := uuid.New()
	tenantID := uuid.New()

	priceRepo := newMockPriceRuleRepo()
	priceRepo.byEquipment[eqID] = &domain.PriceRule{
		BasePriceDay: 5000,
		Tiers:        []domain.DurationTier{{FromDays: 7, Kind: domain.TierDayPrice, Value: 4000}}, // 40.00 EUR per day from 7 days
		IsActive:     true,
	}

	svc := newTestPricingService(priceRepo, newMockEquipmentRepo())

	// Request for 10 days -- should trigger tier 2
	result, err := svc.Calculate(context.Background(), tenantID, PriceCalculationRequest{
		EquipmentID: eqID,
		Days:        10,
		Quantity:    1,
	})
	if err != nil {
		t.Fatalf("Calculate() error: %v", err)
	}

	// SubtotalBase: 5000 * 10 * 1 = 50000 (at base price)
	// Effective:    4000 * 10 * 1 = 40000 (at tier 2 price)
	// TierDiscount: 50000 - 40000 = 10000
	// TotalNet:     40000
	if result.SubtotalBase != 50000 {
		t.Errorf("SubtotalBase = %d, want 50000", result.SubtotalBase)
	}
	if result.TierDiscount != 10000 {
		t.Errorf("TierDiscount = %d, want 10000", result.TierDiscount)
	}
	if result.TotalNet != 40000 {
		t.Errorf("TotalNet = %d, want 40000", result.TotalNet)
	}
}

func TestCalculate_QuantityDiscount(t *testing.T) {
	eqID := uuid.New()
	tenantID := uuid.New()

	priceRepo := newMockPriceRuleRepo()
	priceRepo.byEquipment[eqID] = &domain.PriceRule{
		BasePriceDay:  2000,                                                       // 20.00 EUR per day
		QuantityTiers: []domain.QuantityTier{{FromQuantity: 5, DiscountBP: 1000}}, // 10% off
		IsActive:      true,
	}

	svc := newTestPricingService(priceRepo, newMockEquipmentRepo())

	result, err := svc.Calculate(context.Background(), tenantID, PriceCalculationRequest{
		EquipmentID: eqID,
		Days:        1,
		Quantity:    5,
	})
	if err != nil {
		t.Fatalf("Calculate() error: %v", err)
	}

	// SubtotalBase = 2000 * 1 * 5 = 10000
	// QtyDiscount  = 10000 * 10 / 100 = 1000
	// TotalNet     = 10000 - 1000 = 9000
	if result.QtyDiscount != 1000 {
		t.Errorf("QtyDiscount = %d, want 1000", result.QtyDiscount)
	}
	if result.TotalNet != 9000 {
		t.Errorf("TotalNet = %d, want 9000", result.TotalNet)
	}
}

func TestCalculate_SeasonSurcharge_InSeason(t *testing.T) {
	eqID := uuid.New()
	tenantID := uuid.New()

	seasonStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	seasonEnd := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)

	priceRepo := newMockPriceRuleRepo()
	priceRepo.byEquipment[eqID] = &domain.PriceRule{
		BasePriceDay:   10000, // 100.00 EUR per day
		SeasonStart:    &seasonStart,
		SeasonEnd:      &seasonEnd,
		SeasonAdjustBP: 2000, // 20% surcharge
		IsActive:       true,
	}

	svc := newTestPricingService(priceRepo, newMockEquipmentRepo())

	result, err := svc.Calculate(context.Background(), tenantID, PriceCalculationRequest{
		EquipmentID: eqID,
		Days:        1,
		Quantity:    1,
		Date:        "2026-07-15", // Within season
	})
	if err != nil {
		t.Fatalf("Calculate() error: %v", err)
	}

	// SubtotalBase = 10000
	// SeasonSurcharge = 10000 * 20 / 100 = 2000
	// TotalNet = 10000 + 2000 = 12000
	if result.SeasonSurcharge != 2000 {
		t.Errorf("SeasonSurcharge = %d, want 2000", result.SeasonSurcharge)
	}
	if result.TotalNet != 12000 {
		t.Errorf("TotalNet = %d, want 12000", result.TotalNet)
	}
}

func TestCalculate_SeasonSurcharge_OutOfSeason(t *testing.T) {
	eqID := uuid.New()
	tenantID := uuid.New()

	seasonStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	seasonEnd := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)

	priceRepo := newMockPriceRuleRepo()
	priceRepo.byEquipment[eqID] = &domain.PriceRule{
		BasePriceDay:   10000,
		SeasonStart:    &seasonStart,
		SeasonEnd:      &seasonEnd,
		SeasonAdjustBP: 2000,
		IsActive:       true,
	}

	svc := newTestPricingService(priceRepo, newMockEquipmentRepo())

	result, err := svc.Calculate(context.Background(), tenantID, PriceCalculationRequest{
		EquipmentID: eqID,
		Days:        1,
		Quantity:    1,
		Date:        "2026-02-15", // Outside season
	})
	if err != nil {
		t.Fatalf("Calculate() error: %v", err)
	}

	if result.SeasonSurcharge != 0 {
		t.Errorf("SeasonSurcharge = %d, want 0 (out of season)", result.SeasonSurcharge)
	}
	if result.TotalNet != 10000 {
		t.Errorf("TotalNet = %d, want 10000", result.TotalNet)
	}
}

func TestCalculate_NoPricing_FallbackToEquipment(t *testing.T) {
	eqID := uuid.New()
	tenantID := uuid.New()

	eqRepo := newMockEquipmentRepo()
	eqRepo.equipment[eqID] = &domain.Equipment{
		ID:             eqID,
		RentalPriceDay: 3000,
	}

	svc := newTestPricingService(newMockPriceRuleRepo(), eqRepo)

	result, err := svc.Calculate(context.Background(), tenantID, PriceCalculationRequest{
		EquipmentID: eqID,
		Days:        2,
		Quantity:    1,
	})
	if err != nil {
		t.Fatalf("Calculate() error: %v", err)
	}

	if result.AppliedRule != "equipment_default" {
		t.Errorf("AppliedRule = %q, want \"equipment_default\"", result.AppliedRule)
	}
	if result.TotalNet != 6000 {
		t.Errorf("TotalNet = %d, want 6000", result.TotalNet)
	}
}

func TestCalculate_NoPricingAvailable(t *testing.T) {
	eqID := uuid.New()
	tenantID := uuid.New()

	eqRepo := newMockEquipmentRepo()
	eqRepo.equipment[eqID] = &domain.Equipment{
		ID:             eqID,
		RentalPriceDay: 0, // No price set
	}

	svc := newTestPricingService(newMockPriceRuleRepo(), eqRepo)

	_, err := svc.Calculate(context.Background(), tenantID, PriceCalculationRequest{
		EquipmentID: eqID,
		Days:        1,
		Quantity:    1,
	})
	if err == nil {
		t.Fatal("Calculate() should return error when no pricing available")
	}
	if err != domain.ErrNoPricingAvailable {
		t.Errorf("expected ErrNoPricingAvailable, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// domain.InSeason
// ---------------------------------------------------------------------------

func TestIsInSeason(t *testing.T) {
	tests := []struct {
		name        string
		calcDate    time.Time
		seasonStart time.Time
		seasonEnd   time.Time
		want        bool
	}{
		{
			name:        "within normal season",
			calcDate:    time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC),
			seasonStart: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
			seasonEnd:   time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC),
			want:        true,
		},
		{
			name:        "before normal season",
			calcDate:    time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC),
			seasonStart: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
			seasonEnd:   time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC),
			want:        false,
		},
		{
			name:        "wrapping season - in December",
			calcDate:    time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
			seasonStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			seasonEnd:   time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC),
			want:        true,
		},
		{
			name:        "wrapping season - in January",
			calcDate:    time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
			seasonStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			seasonEnd:   time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC),
			want:        true,
		},
		{
			name:        "wrapping season - outside in June",
			calcDate:    time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
			seasonStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			seasonEnd:   time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC),
			want:        false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := domain.InSeason(tt.calcDate, tt.seasonStart, tt.seasonEnd)
			if got != tt.want {
				t.Errorf("InSeason(%v, %v, %v) = %v, want %v",
					tt.calcDate.Format("2006-01-02"),
					tt.seasonStart.Format("2006-01-02"),
					tt.seasonEnd.Format("2006-01-02"),
					got, tt.want)
			}
		})
	}
}
