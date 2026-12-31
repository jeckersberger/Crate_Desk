package httphandler_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

func TestLegacyTransferWritesCannotClaimPhysicalBooking(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	plan := &domain.WarehouseTransfer{ID: id, TenantID: h.tenantID, Status: domain.TransferStatusPlanned}
	h.transferRepo.transfers[id] = plan
	for _, request := range []struct{ method, path string }{
		{"POST", "/api/v1/warehouse/transfers"},
		{"PUT", "/api/v1/warehouse/transfers/" + id.String() + "/complete"},
	} {
		req := testutil.NewJSONRequest(request.method, request.path, map[string]any{"items": []any{}})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		w := h.do(req)
		testutil.AssertStatus(t, w, 409)
		testutil.AssertBodyContains(t, w, "STOCK_TRANSFER_REQUIRED")
	}
	if len(h.transferRepo.transfers) != 1 || plan.Status != domain.TransferStatusPlanned || plan.CompletedAt != nil {
		t.Fatal("legacy transfer endpoint changed stock-plan history")
	}
}

func TestLegacyTransferHistoryRemainsTenantScoped(t *testing.T) {
	h := newTestHarness()
	id, foreign := uuid.New(), uuid.New()
	h.transferRepo.transfers[id] = &domain.WarehouseTransfer{ID: id, TenantID: h.tenantID, Status: domain.TransferStatusPlanned}
	h.transferRepo.transfers[foreign] = &domain.WarehouseTransfer{ID: foreign, TenantID: uuid.New(), Status: domain.TransferStatusPlanned}
	for _, path := range []string{"/api/v1/warehouse/transfers", "/api/v1/warehouse/transfers/" + id.String()} {
		req := testutil.NewJSONRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		w := h.do(req)
		testutil.AssertStatus(t, w, 200)
		testutil.AssertBodyContains(t, w, id.String())
	}
	req := testutil.NewJSONRequest("GET", "/api/v1/warehouse/transfers/"+foreign.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(req), 404)
	testutil.AssertStatus(t, h.do(testutil.NewJSONRequest("POST", "/api/v1/warehouse/transfers", nil)), 401)
}
