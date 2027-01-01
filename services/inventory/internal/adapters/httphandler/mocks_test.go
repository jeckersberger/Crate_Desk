package httphandler_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock Equipment Repository
// ---------------------------------------------------------------------------

type mockEquipmentRepo struct {
	mu    sync.RWMutex
	items map[uuid.UUID]*domain.Equipment
}

func newMockEquipmentRepo() *mockEquipmentRepo {
	return &mockEquipmentRepo{items: make(map[uuid.UUID]*domain.Equipment)}
}

func (m *mockEquipmentRepo) Create(_ context.Context, eq *domain.Equipment) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Check duplicate barcode.
	if eq.Barcode != "" {
		for _, e := range m.items {
			if e.Barcode == eq.Barcode && e.TenantID == eq.TenantID {
				return domain.ErrDuplicateBarcode
			}
		}
	}

	m.items[eq.ID] = eq
	return nil
}

func (m *mockEquipmentRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Equipment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if eq, ok := m.items[id]; ok && eq.TenantID == tenantID {
		return eq, nil
	}
	return nil, domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) GetByBarcode(_ context.Context, tenantID uuid.UUID, barcode string) (*domain.Equipment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, eq := range m.items {
		if eq.Barcode == barcode && eq.TenantID == tenantID {
			return eq, nil
		}
	}
	return nil, domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) GetByRFID(_ context.Context, tenantID uuid.UUID, rfidTag string) (*domain.Equipment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, eq := range m.items {
		if eq.RFIDTag == rfidTag && eq.TenantID == tenantID {
			return eq, nil
		}
	}
	return nil, domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) GetBySerialNumber(_ context.Context, tenantID uuid.UUID, sn string) (*domain.Equipment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, eq := range m.items {
		if eq.SerialNumber == sn && eq.TenantID == tenantID {
			return eq, nil
		}
	}
	return nil, domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) ResolveCandidates(_ context.Context, tenantID uuid.UUID, identifier, kind string, _ *uuid.UUID) ([]domain.ScanCandidate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := []domain.ScanCandidate{}
	for _, eq := range m.items {
		if eq.TenantID != tenantID {
			continue
		}
		barcode := eq.Barcode == identifier
		serial := eq.SerialNumber == identifier
		rfid := eq.RFIDTag != "" && strings.EqualFold(strings.TrimSpace(eq.RFIDTag), strings.TrimSpace(identifier))
		if (kind == "" && (barcode || serial || rfid)) || (kind == "barcode" && barcode) || (kind == "serial" && serial) || (kind == "rfid" && rfid) {
			ids = append(ids, domain.ScanCandidate{ID: eq.ID, Name: eq.Name, Origin: domain.Origin("")})
		}
	}
	return ids, nil
}

func (m *mockEquipmentRepo) MatchCodes(context.Context, uuid.UUID, []string) ([]domain.CodeMatch, error) {
	return []domain.CodeMatch{}, nil
}

func (m *mockEquipmentRepo) List(_ context.Context, tenantID uuid.UUID, filter domain.EquipmentFilter) ([]*domain.Equipment, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.Equipment
	for _, eq := range m.items {
		if eq.TenantID != tenantID || !eq.IsActive {
			continue
		}
		if filter.CategoryID != nil && (eq.CategoryID == nil || *eq.CategoryID != *filter.CategoryID) {
			continue
		}
		if filter.Status != nil && eq.Status != *filter.Status {
			continue
		}
		if filter.Condition != nil && eq.Condition != *filter.Condition {
			continue
		}
		result = append(result, eq)
	}

	total := int64(len(result))
	page := filter.Page
	perPage := filter.PerPage
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	start := (page - 1) * perPage
	if start >= len(result) {
		return []*domain.Equipment{}, total, nil
	}
	end := start + perPage
	if end > len(result) {
		end = len(result)
	}
	return result[start:end], total, nil
}

func (m *mockEquipmentRepo) Update(_ context.Context, eq *domain.Equipment) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.items[eq.ID]; !ok {
		return domain.ErrEquipmentNotFound
	}
	m.items[eq.ID] = eq
	return nil
}

func (m *mockEquipmentRepo) UpdateStatus(_ context.Context, id, tenantID uuid.UUID, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, eq := range m.items {
		if eq.ID == id && eq.TenantID == tenantID {
			eq.Status = status
			return nil
		}
	}
	return domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) UpdateCondition(_ context.Context, id, tenantID uuid.UUID, condition string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, eq := range m.items {
		if eq.ID == id && eq.TenantID == tenantID {
			eq.Condition = condition
			return nil
		}
	}
	return domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) AssignRFID(_ context.Context, id, tenantID uuid.UUID, rfidTag string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Check duplicate RFID.
	for _, eq := range m.items {
		if eq.RFIDTag == rfidTag && eq.TenantID == tenantID && eq.ID != id {
			return domain.ErrDuplicateRFID
		}
	}

	for _, eq := range m.items {
		if eq.ID == id && eq.TenantID == tenantID {
			eq.RFIDTag = rfidTag
			return nil
		}
	}
	return domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) Deactivate(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, eq := range m.items {
		if eq.ID == id && eq.TenantID == tenantID {
			eq.IsActive = false
			return nil
		}
	}
	return domain.ErrEquipmentNotFound
}

func (m *mockEquipmentRepo) Search(_ context.Context, tenantID uuid.UUID, _ string, _ int, _ int) ([]*domain.Equipment, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.Equipment
	for _, eq := range m.items {
		if eq.TenantID == tenantID && eq.IsActive {
			result = append(result, eq)
		}
	}
	return result, int64(len(result)), nil
}

// ---------------------------------------------------------------------------
// Mock Equipment History Repository
// ---------------------------------------------------------------------------

type mockHistoryRepo struct {
	mu      sync.RWMutex
	entries []*domain.EquipmentHistory
}

func newMockHistoryRepo() *mockHistoryRepo {
	return &mockHistoryRepo{}
}

func (m *mockHistoryRepo) Record(_ context.Context, entry *domain.EquipmentHistory) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, entry)
	return nil
}

func (m *mockHistoryRepo) ListByEquipment(_ context.Context, equipmentID, _ uuid.UUID, page, perPage int) ([]*domain.EquipmentHistory, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.EquipmentHistory
	for _, e := range m.entries {
		if e.EquipmentID == equipmentID {
			result = append(result, e)
		}
	}
	total := int64(len(result))
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	start := (page - 1) * perPage
	if start >= len(result) {
		return []*domain.EquipmentHistory{}, total, nil
	}
	end := start + perPage
	if end > len(result) {
		end = len(result)
	}
	return result[start:end], total, nil
}

// ---------------------------------------------------------------------------
// Mock Category Repository
// ---------------------------------------------------------------------------

type mockCategoryRepo struct {
	mu    sync.RWMutex
	items map[uuid.UUID]*domain.Category
	// For has-children / has-equipment checks
	children  map[uuid.UUID]bool
	equipment map[uuid.UUID]bool
}

func newMockCategoryRepo() *mockCategoryRepo {
	return &mockCategoryRepo{
		items:     make(map[uuid.UUID]*domain.Category),
		children:  make(map[uuid.UUID]bool),
		equipment: make(map[uuid.UUID]bool),
	}
}

func (m *mockCategoryRepo) Create(_ context.Context, cat *domain.Category) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[cat.ID] = cat
	return nil
}

func (m *mockCategoryRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Category, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if cat, ok := m.items[id]; ok && cat.TenantID == tenantID {
		return cat, nil
	}
	return nil, domain.ErrCategoryNotFound
}

func (m *mockCategoryRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.Category, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.Category
	for _, cat := range m.items {
		if cat.TenantID == tenantID {
			result = append(result, cat)
		}
	}
	return result, nil
}

func (m *mockCategoryRepo) Update(_ context.Context, cat *domain.Category) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.items[cat.ID]; !ok {
		return domain.ErrCategoryNotFound
	}
	m.items[cat.ID] = cat
	return nil
}

func (m *mockCategoryRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, cat := range m.items {
		if cat.ID == id && cat.TenantID == tenantID {
			delete(m.items, id)
			return nil
		}
	}
	return domain.ErrCategoryNotFound
}

func (m *mockCategoryRepo) HasChildren(_ context.Context, id, _ uuid.UUID) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.children[id], nil
}

func (m *mockCategoryRepo) HasEquipment(_ context.Context, id, _ uuid.UUID) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.equipment[id], nil
}

// ---------------------------------------------------------------------------
// Mock Equipment Type Repository
// ---------------------------------------------------------------------------

type mockEquipmentTypeRepo struct {
	mu    sync.RWMutex
	items map[uuid.UUID]*domain.EquipmentType
}

func newMockEquipmentTypeRepo() *mockEquipmentTypeRepo {
	return &mockEquipmentTypeRepo{items: make(map[uuid.UUID]*domain.EquipmentType)}
}

func (m *mockEquipmentTypeRepo) Create(_ context.Context, et *domain.EquipmentType) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[et.ID] = et
	return nil
}

func (m *mockEquipmentTypeRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.EquipmentType, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if et, ok := m.items[id]; ok && et.TenantID == tenantID {
		return et, nil
	}
	return nil, domain.ErrEquipmentTypeNotFound
}

func (m *mockEquipmentTypeRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.EquipmentType, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.EquipmentType
	for _, et := range m.items {
		if et.TenantID == tenantID {
			result = append(result, et)
		}
	}
	return result, nil
}

func (m *mockEquipmentTypeRepo) Update(_ context.Context, et *domain.EquipmentType) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.items[et.ID]; !ok {
		return domain.ErrEquipmentTypeNotFound
	}
	m.items[et.ID] = et
	return nil
}

func (m *mockEquipmentTypeRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, et := range m.items {
		if et.ID == id && et.TenantID == tenantID {
			delete(m.items, id)
			return nil
		}
	}
	return domain.ErrEquipmentTypeNotFound
}

// ---------------------------------------------------------------------------
// Mock Flightcase Repository
// ---------------------------------------------------------------------------

type mockFlightcaseRepo struct {
	mu    sync.RWMutex
	cases map[uuid.UUID]*domain.Flightcase
	items map[uuid.UUID]*domain.FlightcaseItem
}

func newMockFlightcaseRepo() *mockFlightcaseRepo {
	return &mockFlightcaseRepo{
		cases: make(map[uuid.UUID]*domain.Flightcase),
		items: make(map[uuid.UUID]*domain.FlightcaseItem),
	}
}

func (m *mockFlightcaseRepo) Create(_ context.Context, fc *domain.Flightcase) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cases[fc.ID] = fc
	return nil
}

func (m *mockFlightcaseRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Flightcase, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if fc, ok := m.cases[id]; ok && fc.TenantID == tenantID {
		return fc, nil
	}
	return nil, domain.ErrFlightcaseNotFound
}

func (m *mockFlightcaseRepo) List(_ context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.Flightcase, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.Flightcase
	for _, fc := range m.cases {
		if fc.TenantID == tenantID && fc.IsActive {
			result = append(result, fc)
		}
	}
	total := int64(len(result))
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	start := (page - 1) * perPage
	if start >= len(result) {
		return []*domain.Flightcase{}, total, nil
	}
	end := start + perPage
	if end > len(result) {
		end = len(result)
	}
	return result[start:end], total, nil
}

func (m *mockFlightcaseRepo) Update(_ context.Context, fc *domain.Flightcase) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.cases[fc.ID]; !ok {
		return domain.ErrFlightcaseNotFound
	}
	m.cases[fc.ID] = fc
	return nil
}

func (m *mockFlightcaseRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, fc := range m.cases {
		if fc.ID == id && fc.TenantID == tenantID {
			delete(m.cases, id)
			return nil
		}
	}
	return domain.ErrFlightcaseNotFound
}

func (m *mockFlightcaseRepo) AddItem(_ context.Context, item *domain.FlightcaseItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[item.ID] = item
	return nil
}

func (m *mockFlightcaseRepo) RemoveItem(_ context.Context, id, _ uuid.UUID, caseID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if item, ok := m.items[id]; !ok || item.FlightcaseID != caseID {
		return fmt.Errorf("flightcase item not found")
	}
	delete(m.items, id)
	return nil
}

func (m *mockFlightcaseRepo) GetItems(_ context.Context, flightcaseID, _ uuid.UUID) ([]*domain.FlightcaseItem, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.FlightcaseItem
	for _, item := range m.items {
		if item.FlightcaseID == flightcaseID {
			result = append(result, item)
		}
	}
	return result, nil
}

// ---------------------------------------------------------------------------
// Mock Bundle Repository
// ---------------------------------------------------------------------------

type mockBundleRepo struct {
	mu      sync.RWMutex
	bundles map[uuid.UUID]*domain.Bundle
	items   map[uuid.UUID]*domain.BundleItem
}

func newMockBundleRepo() *mockBundleRepo {
	return &mockBundleRepo{
		bundles: make(map[uuid.UUID]*domain.Bundle),
		items:   make(map[uuid.UUID]*domain.BundleItem),
	}
}

func (m *mockBundleRepo) Create(_ context.Context, b *domain.Bundle) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bundles[b.ID] = b
	return nil
}

func (m *mockBundleRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Bundle, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if b, ok := m.bundles[id]; ok && b.TenantID == tenantID {
		// Eager-load items.
		var bundleItems []*domain.BundleItem
		for _, item := range m.items {
			if item.BundleID == id {
				bundleItems = append(bundleItems, item)
			}
		}
		b.Items = bundleItems
		return b, nil
	}
	return nil, domain.ErrBundleNotFound
}

func (m *mockBundleRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.Bundle, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.Bundle
	for _, b := range m.bundles {
		if b.TenantID == tenantID {
			result = append(result, b)
		}
	}
	return result, nil
}

func (m *mockBundleRepo) Update(_ context.Context, b *domain.Bundle) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.bundles[b.ID]; !ok {
		return domain.ErrBundleNotFound
	}
	m.bundles[b.ID] = b
	return nil
}

func (m *mockBundleRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, b := range m.bundles {
		if b.ID == id && b.TenantID == tenantID {
			delete(m.bundles, id)
			return nil
		}
	}
	return domain.ErrBundleNotFound
}

func (m *mockBundleRepo) AddItem(_ context.Context, item *domain.BundleItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[item.ID] = item
	return nil
}

func (m *mockBundleRepo) RemoveItem(_ context.Context, id, _ uuid.UUID, bundleID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.items[id]
	if !ok || item.BundleID != bundleID {
		return fmt.Errorf("bundle item not found")
	}
	delete(m.items, id)
	return nil
}

func (m *mockBundleRepo) GetItems(_ context.Context, bundleID, _ uuid.UUID) ([]*domain.BundleItem, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*domain.BundleItem
	for _, item := range m.items {
		if item.BundleID == bundleID {
			result = append(result, item)
		}
	}
	return result, nil
}

// ---------------------------------------------------------------------------
// Mock Availability Repository
// ---------------------------------------------------------------------------

type mockAvailabilityRepo struct{}

func (m *mockAvailabilityRepo) GetEquipmentAvailability(_ context.Context, _ uuid.UUID, id uuid.UUID, from, to time.Time) (*domain.EquipmentAvailability, error) {
	return &domain.EquipmentAvailability{EquipmentID: id, From: from, To: to, Bookings: []domain.AvailabilityBooking{}, Intervals: []domain.AvailabilityInterval{}}, nil
}

func (m *mockAvailabilityRepo) GetEquipmentAvailabilities(ctx context.Context, tenant uuid.UUID, windows []domain.EquipmentWindow) ([]*domain.EquipmentAvailability, error) {
	result := []*domain.EquipmentAvailability{}
	for _, w := range windows {
		detail, _ := m.GetEquipmentAvailability(ctx, tenant, w.EquipmentID, w.From, w.To)
		result = append(result, detail)
	}
	return result, nil
}

func newMockAvailabilityRepo() *mockAvailabilityRepo {
	return &mockAvailabilityRepo{}
}

func (m *mockAvailabilityRepo) GetTypeAvailability(_ context.Context, _ uuid.UUID, _ domain.AvailabilityFilter) ([]domain.TypeAvailabilitySummary, error) {
	return []domain.TypeAvailabilitySummary{
		{
			EquipmentTypeID: uuid.New(),
			Name:            "Test Type",
			TotalQuantity:   10,
			Reserved:        2,
			InMaintenance:   1,
			Available:       7,
			AvailabilityPct: 70,
		},
	}, nil
}

func (m *mockAvailabilityRepo) GetEquipmentBookings(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ time.Time, _ time.Time) ([]domain.EquipmentBooking, error) {
	return []domain.EquipmentBooking{}, nil
}

func (m *mockAvailabilityRepo) ListShortages(_ context.Context, _ uuid.UUID, from, to time.Time) ([]domain.EquipmentShortage, error) {
	return []domain.EquipmentShortage{{EquipmentID: uuid.New(), EquipmentName: "Test", Required: 2, Missing: 2, From: from, To: to, Projects: []domain.ShortageProject{}}}, nil
}

// ---------------------------------------------------------------------------
// Mock Price Rule Repository
// ---------------------------------------------------------------------------

type mockPriceRuleRepo struct {
	mu        sync.RWMutex
	rules     map[uuid.UUID]*domain.PriceRule
	equipment *mockEquipmentRepo
	factors   []domain.DurationTier

	billingDay string
}

func newMockPriceRuleRepo() *mockPriceRuleRepo {
	return &mockPriceRuleRepo{rules: make(map[uuid.UUID]*domain.PriceRule)}
}

func (m *mockPriceRuleRepo) Create(_ context.Context, rule *domain.PriceRule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules[rule.ID] = rule
	return nil
}

func (m *mockPriceRuleRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.PriceRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if r, ok := m.rules[id]; ok && r.TenantID == tenantID {
		return r, nil
	}
	return nil, domain.ErrPriceRuleNotFound
}

func (m *mockPriceRuleRepo) List(_ context.Context, tenantID uuid.UUID, filter domain.PriceRuleFilter) ([]*domain.PriceRule, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := []*domain.PriceRule{}
	for _, r := range m.rules {
		if r.TenantID == tenantID && (filter.EquipmentID == nil || r.EquipmentID != nil && *r.EquipmentID == *filter.EquipmentID) {
			result = append(result, r)
		}
	}
	total := int64(len(result))
	start := min((filter.Page-1)*filter.PerPage, len(result))
	return result[start:min(start+filter.PerPage, len(result))], total, nil
}

func (m *mockPriceRuleRepo) Update(_ context.Context, rule *domain.PriceRule) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.rules[rule.ID]; !ok {
		return domain.ErrPriceRuleNotFound
	}
	m.rules[rule.ID] = rule
	return nil
}

func (m *mockPriceRuleRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, r := range m.rules {
		if r.ID == id && r.TenantID == tenantID {
			delete(m.rules, id)
			return nil
		}
	}
	return domain.ErrPriceRuleNotFound
}

func (m *mockPriceRuleRepo) Factors(context.Context, uuid.UUID) ([]domain.DurationTier, error) {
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

func (m *mockPriceRuleRepo) SaveFactors(_ context.Context, _, _ uuid.UUID, factors []domain.DurationTier) error {
	m.factors = factors
	return nil
}

func (m *mockPriceRuleRepo) LoadTypes(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]domain.PricedType, error) {
	return nil, nil
}

func (m *mockPriceRuleRepo) LoadBasis(ctx context.Context, tenantID uuid.UUID, equipmentIDs, _ []uuid.UUID) (*domain.PriceBasis, error) {
	basis := &domain.PriceBasis{Equipment: map[uuid.UUID]domain.PricedItem{}, DeviceRules: map[uuid.UUID]*domain.PriceRule{}, Factors: m.factors}
	for _, rule := range m.rules {
		if rule.TenantID == tenantID && rule.EquipmentID != nil {
			basis.DeviceRules[*rule.EquipmentID] = rule
		}
	}
	for _, id := range equipmentIDs {
		if item, err := m.equipment.GetByID(ctx, id, tenantID); err == nil {
			basis.Equipment[id] = domain.PricedItem{Name: item.Name, DayPrice: item.RentalPriceDay, WeekPrice: item.RentalPriceWeek}
		}
	}
	return basis, nil
}

type mockCustomers struct{}

func (mockCustomers) CustomerDiscount(context.Context, string, uuid.UUID, uuid.UUID) (int64, error) {
	return 1000, nil
}
