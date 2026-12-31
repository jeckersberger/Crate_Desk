package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

// ---------------------------------------------------------------------------
// Pricing — CalculatePrice
// ---------------------------------------------------------------------------

func TestPricingCalculatePrice_Success(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()
	h.seedEquipment(eqID, "Price Item")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+eqID.String()+"/calculate-price", map[string]any{
		"days":     5,
		"quantity": 2,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "total_net")
}

func TestPricingCalculatePrice_EquipmentNotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+uuid.New().String()+"/calculate-price", map[string]any{
		"days":     1,
		"quantity": 1,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	// No rule, equipment not found -- will get 404 or 500
	if w.Code != 404 && w.Code != 500 {
		t.Errorf("expected 404 or 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestPricingCalculatePrice_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()
	h.seedEquipment(eqID, "Price Item")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+eqID.String()+"/calculate-price", map[string]any{
		"days": 1,
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestPricingCalculatePrice_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/bad-uuid/calculate-price", map[string]any{
		"days": 1,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestPricingCalculatePrice_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+uuid.New().String()+"/calculate-price", map[string]any{
		"days": 1,
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// PriceRules — List
// ---------------------------------------------------------------------------

func TestPriceRuleList_Success(t *testing.T) {
	h := newTestHarness()
	h.seedPriceRule(uuid.New(), 5000)

	req := testutil.NewJSONRequest("GET", "/api/v1/price-rules", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestPriceRuleList_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/price-rules", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// PriceRules — Create
// ---------------------------------------------------------------------------

func TestPriceRuleCreate_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/price-rules", map[string]any{
		"equipment_id":   uuid.New(),
		"base_price_day": 5000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "base_price_day")
}

func TestPriceRuleCreate_ManagerAllowed(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/price-rules", map[string]any{
		"equipment_id":   uuid.New(),
		"base_price_day": 3000,
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

func TestPriceRuleCreate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/price-rules", map[string]any{
		"equipment_id":   uuid.New(),
		"base_price_day": 3000,
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

// ---------------------------------------------------------------------------
// PriceRules — Update
// ---------------------------------------------------------------------------

func TestPriceRuleUpdate_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedPriceRule(id, 5000)

	req := testutil.NewJSONRequest("PUT", "/api/v1/price-rules/"+id.String(), map[string]any{
		"base_price_day": 6000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestPriceRuleUpdate_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/price-rules/"+uuid.New().String(), map[string]any{
		"base_price_day": 6000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestPriceRuleUpdate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedPriceRule(id, 5000)

	req := testutil.NewJSONRequest("PUT", "/api/v1/price-rules/"+id.String(), map[string]any{
		"base_price_day": 6000,
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestPriceRuleUpdate_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/price-rules/bad-uuid", map[string]any{
		"base_price_day": 6000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}
