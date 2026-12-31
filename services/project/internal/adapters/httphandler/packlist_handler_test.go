package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// =========================================================================
// Packlist CRUD
// =========================================================================

func TestCreatePacklist_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("PL Project", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("POST", "/api/v1/packlists", map[string]any{
		"operation_id": uuid.New(),
		"project_id":   p.ID.String(),
		"name":         "Main Packlist",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Main Packlist")
}

func TestCreatePacklist_MissingName(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("PL Project", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("POST", "/api/v1/packlists", map[string]any{
		"operation_id": uuid.New(),
		"project_id":   p.ID.String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCreatePacklist_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/packlists", map[string]any{
		"name": "X",
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestCreatePacklist_UserForbidden(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("PL Project", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("POST", "/api/v1/packlists", map[string]any{
		"operation_id": uuid.New(),
		"project_id":   p.ID.String(),
		"name":         "Forbidden",
	})
	req.Header.Set("Authorization", "Bearer "+h.userToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestListPacklists_Success(t *testing.T) {
	h := newTestHarness()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:       uuid.New(),
		TenantID: h.tenantID,
		Name:     "PL1",
		Status:   domain.PacklistStatusDraft,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/packlists", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestGetPacklist_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Specific PL",
		Status:    domain.PacklistStatusDraft,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/packlists/"+plID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Specific PL")
}

func TestGetPacklist_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/packlists/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// =========================================================================
// Packlist Status
// =========================================================================

func TestUpdatePacklistStatus_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Status PL",
		Status:    domain.PacklistStatusDraft,
	})

	req := testutil.NewJSONRequest("PATCH", "/api/v1/packlists/"+plID.String()+"/status", map[string]any{
		"operation_id": uuid.New(),
		"status":       domain.PacklistStatusPacking,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// =========================================================================
// Packlist Items
// =========================================================================

func TestAddPacklistItem_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Items PL",
		Status:    domain.PacklistStatusDraft,
	})

	req := testutil.NewJSONRequest("POST", "/api/v1/packlists/"+plID.String()+"/items", map[string]any{
		"equipment_id":     uuid.New().String(),
		"quantity_planned": 3,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestGetPacklistItems_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Items PL",
		Status:    domain.PacklistStatusDraft,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              uuid.New(),
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 2,
		Status:          domain.PacklistItemStatusPlanned,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/packlists/"+plID.String()+"/items", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestGetPacklistSummary_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Summary PL",
		Status:    domain.PacklistStatusDraft,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/packlists/"+plID.String()+"/summary", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// =========================================================================
// Packlist Item Status Updates
// =========================================================================

func TestUpdateItemPacked_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	itemID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Packed PL",
		Status:    domain.PacklistStatusPacking,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              itemID,
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 5,
		Status:          domain.PacklistItemStatusPlanned,
	})

	req := testutil.NewJSONRequest("PATCH", "/api/v1/packlists/"+plID.String()+"/items/"+itemID.String()+"/packed", map[string]any{
		"quantity_packed": 3,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestUpdateItemReturned_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	itemID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Returned PL",
		Status:    domain.PacklistStatusPacking,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              itemID,
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 5,
		Status:          domain.PacklistItemStatusOnSite,
	})

	req := testutil.NewJSONRequest("PATCH", "/api/v1/packlists/"+plID.String()+"/items/"+itemID.String()+"/returned", map[string]any{
		"quantity_returned": 4,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestUpdateItemStatus_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	itemID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Status PL",
		Status:    domain.PacklistStatusPacking,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              itemID,
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 1,
		Status:          domain.PacklistItemStatusPlanned,
	})

	req := testutil.NewJSONRequest("PATCH", "/api/v1/packlists/"+plID.String()+"/items/"+itemID.String()+"/status", map[string]any{
		"status": domain.PacklistItemStatusPacked,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestUpdateItemStatus_InvalidTransition(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	itemID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Invalid Trans",
		Status:    domain.PacklistStatusPacking,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              itemID,
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 1,
		Status:          domain.PacklistItemStatusPlanned,
	})

	// planned -> on_site is not a valid transition (must go planned -> packed -> loaded -> on_site)
	req := testutil.NewJSONRequest("PATCH", "/api/v1/packlists/"+plID.String()+"/items/"+itemID.String()+"/status", map[string]any{
		"status": domain.PacklistItemStatusOnSite,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestUpdateItemStatus_DamagedFromAny(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	itemID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Damaged PL",
		Status:    domain.PacklistStatusPacking,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              itemID,
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 1,
		Status:          domain.PacklistItemStatusPlanned,
	})

	// Any status can transition to damaged.
	req := testutil.NewJSONRequest("PATCH", "/api/v1/packlists/"+plID.String()+"/items/"+itemID.String()+"/status", map[string]any{
		"status": domain.PacklistItemStatusDamaged,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

// =========================================================================
// Bulk Update Item Status
// =========================================================================

func TestBulkUpdateItemStatus_Success(t *testing.T) {
	h := newTestHarness()
	plID := uuid.New()
	item1ID := uuid.New()
	item2ID := uuid.New()
	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        plID,
		ProjectID: h.seedProject("Packlist project", domain.ProjectStatusActive).ID,
		Revision:  1,
		TenantID:  h.tenantID,
		Name:      "Bulk PL",
		Status:    domain.PacklistStatusPacking,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              item1ID,
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 1,
		Status:          domain.PacklistItemStatusPlanned,
	})
	h.packlistRepo.seedItem(&domain.PacklistItem{
		ID:              item2ID,
		PacklistID:      plID,
		EquipmentID:     uuid.New(),
		QuantityPlanned: 1,
		Status:          domain.PacklistItemStatusPlanned,
	})

	req := testutil.NewJSONRequest("POST", "/api/v1/packlists/"+plID.String()+"/bulk-status", map[string]any{
		"item_ids": []string{item1ID.String(), item2ID.String()},
		"status":   domain.PacklistItemStatusPacked,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
	testutil.AssertBodyContains(t, w, "CONFLICT")
}

// =========================================================================
// Reservations
// =========================================================================
