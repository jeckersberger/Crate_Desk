package httphandler_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// ==========================================================================
// Health
// ==========================================================================

func TestHealth_OK(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/health", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
}

// ==========================================================================
// Invoice CRUD
// ==========================================================================

func TestInvoice_Create_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/invoices", map[string]any{
		"customer_name":  "Mustermann GmbH",
		"customer_email": "info@mustermann.de",
		"invoice_date":   "2026-04-10",
		"due_date":       "2026-05-10",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Mustermann GmbH")
	testutil.AssertBodyContains(t, w, `"invoice_number":""`)
}

func TestInvoice_Create_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/invoices", map[string]any{
		"customer_name": "Test",
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestInvoice_Create_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/invoices", map[string]any{
		"customer_name": "Test",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 403)
}

func TestInvoice_Create_MissingCustomerName(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/invoices", map[string]any{
		"customer_email": "test@test.de",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	// Missing customer_name -> 400
	testutil.AssertStatus(t, w, 400)
}

func TestInvoice_Create_WithItems(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/invoices", map[string]any{
		"customer_name": "Bundle Kunde",
		"items": []map[string]any{
			{"description": "Lautsprecher", "quantity": 2, "unit_price": 5000},
		},
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Bundle Kunde")
}

func TestInvoice_Get_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/"+inv.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, inv.ID.String())
}

func TestInvoice_Get_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 404)
}

func TestInvoice_Get_InvalidUUID(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 400)
}

func TestInvoice_List_Success(t *testing.T) {
	h := newTestHarness()
	h.seedInvoice(domain.StatusDraft)
	h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("GET", "/api/v1/invoices", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "meta")
}

func TestInvoice_List_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/invoices", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestInvoice_Update_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("PUT", "/api/v1/invoices/"+inv.ID.String(), map[string]any{
		"customer_name": "Neuer Kunde",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Neuer Kunde")
}

func TestInvoice_Update_NotDraft(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusFinalized)

	req := testutil.NewJSONRequest("PUT", "/api/v1/invoices/"+inv.ID.String(), map[string]any{
		"customer_name": "Should Fail",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestInvoice_Delete_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/invoices/"+inv.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestInvoice_Delete_ManagerForbidden(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/invoices/"+inv.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	// Delete requires admin role
	testutil.AssertStatus(t, w, 403)
}

func TestInvoice_Delete_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("DELETE", "/api/v1/invoices/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 404)
}

// ==========================================================================
// Invoice Search
// ==========================================================================

func TestInvoice_Search_Success(t *testing.T) {
	h := newTestHarness()
	h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/search?q=RE-2026-00001", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestInvoice_Search_MissingQuery(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/search", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 400)
}

// ==========================================================================
// Invoice Items
// ==========================================================================

func TestInvoice_AddItem_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("POST", "/api/v1/invoices/"+inv.ID.String()+"/items", map[string]any{
		"description": "Mischpult",
		"quantity":    1,
		"unit_price":  15000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Mischpult")
}

func TestInvoice_AddItem_NotDraft(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusFinalized)

	req := testutil.NewJSONRequest("POST", "/api/v1/invoices/"+inv.ID.String()+"/items", map[string]any{
		"description": "Should Fail",
		"quantity":    1,
		"unit_price":  100,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestInvoice_ListItems_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(inv.ID)

	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/"+inv.ID.String()+"/items", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Testposition")
}

func TestInvoice_RemoveItem_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)
	item := h.seedInvoiceItem(inv.ID)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/invoices/"+inv.ID.String()+"/items/"+item.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

// ==========================================================================
// Payments
// ==========================================================================

func TestInvoice_ListPayments_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusFinalized)

	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/"+inv.ID.String()+"/payments", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestInvoice_ListPayments_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/invoices/"+uuid.New().String()+"/payments", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

// ==========================================================================
// GoBD Finalization + Hash Chain (CRITICAL)
// ==========================================================================

func TestInvoice_Finalize_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(inv.ID)

	req := testutil.NewJSONRequest("PATCH", "/api/v1/invoices/"+inv.ID.String()+"/finalize", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "finalized")
	testutil.AssertBodyContains(t, w, "hash")
}

func TestInvoice_Finalize_RejectsVatForSmallBusiness(t *testing.T) {
	h := newTestHarness()
	h.company.issuer.SmallBusiness = true
	inv := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(inv.ID)
	path := "/api/v1/invoices/" + inv.ID.String()
	w := h.as("POST", path+"/finalize", nil)
	testutil.AssertStatus(t, w, 400)
	testutil.AssertBodyContains(t, w, "Kleinunternehmerregelung")

	testutil.AssertStatus(t, h.as("PUT", path, map[string]any{"kleinunternehmer": true}), 200)
	testutil.AssertStatus(t, h.as("POST", path+"/finalize", nil), 200)
	if done := h.store.invoices[inv.ID]; done.TotalVat != 0 || done.TotalGross != done.TotalNet {
		t.Fatalf("Umsatzsteuer trotz Kleinunternehmerregelung: %+v", done)
	}
}

func TestInvoice_Finalize_NotDraft(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusFinalized)

	req := testutil.NewJSONRequest("PATCH", "/api/v1/invoices/"+inv.ID.String()+"/finalize", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestInvoice_Finalize_HashChain(t *testing.T) {
	h := newTestHarness()

	// First invoice — finalize
	inv1 := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(inv1.ID)

	req1 := testutil.NewJSONRequest("PATCH", "/api/v1/invoices/"+inv1.ID.String()+"/finalize", nil)
	req1.Header.Set("Authorization", "Bearer "+h.adminToken())
	w1 := h.do(req1)
	testutil.AssertStatus(t, w1, 200)

	// Get the hash from the first finalized invoice
	finalized1 := h.store.invoices[inv1.ID]
	if finalized1.Hash == "" {
		t.Fatal("first invoice should have a hash after finalization")
	}
	if finalized1.PreviousHash != "" {
		t.Fatalf("first invoice previous_hash should be empty, got %q", finalized1.PreviousHash)
	}

	// Second invoice — finalize (should chain to first)
	inv2 := &domain.Invoice{
		ID:           uuid.New(),
		TenantID:     h.tenantID,
		InvoiceType:  domain.InvoiceTypeInvoice,
		Status:       domain.StatusDraft,
		CustomerName: "Zweiter Kunde",
		InvoiceDate:  "2026-04-02",
		DueDate:      "2026-05-02",
		VatRate:      1900,
	}
	h.store.invoices[inv2.ID] = *inv2

	item2 := &domain.InvoiceItem{
		ID:          uuid.New(),
		TenantID:    h.tenantID,
		InvoiceID:   inv2.ID,
		Description: "Zweite Position",
		Quantity:    domain.Whole(1),
		UnitPrice:   8000,
		VatRate:     1900,
		Position:    1,
	}
	h.store.items[item2.ID] = *item2

	req2 := testutil.NewJSONRequest("PATCH", "/api/v1/invoices/"+inv2.ID.String()+"/finalize", nil)
	req2.Header.Set("Authorization", "Bearer "+h.adminToken())
	w2 := h.do(req2)
	testutil.AssertStatus(t, w2, 200)

	finalized2 := h.store.invoices[inv2.ID]
	if finalized2.Hash == "" {
		t.Fatal("second invoice should have a hash after finalization")
	}
	if finalized2.PreviousHash != finalized1.Hash {
		t.Fatalf("second invoice previous_hash should be %q, got %q", finalized1.Hash, finalized2.PreviousHash)
	}
	if finalized2.Hash == finalized1.Hash {
		t.Fatal("second invoice hash must differ from first invoice hash")
	}
}

func TestInvoice_Finalize_POST_Also_Works(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(inv.ID)

	// POST should also trigger finalization (router has both PATCH and POST)
	req := testutil.NewJSONRequest("POST", "/api/v1/invoices/"+inv.ID.String()+"/finalize", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "finalized")
}

// ==========================================================================
// Reversal (Stornierung)
// ==========================================================================

func TestInvoice_CreateReversal_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusFinalized)
	h.seedInvoiceItem(inv.ID)

	req := testutil.NewJSONRequest("POST", "/api/v1/invoices/"+inv.ID.String()+"/reversal", map[string]any{
		"reason": "Kundenwunsch",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "ST-")
	testutil.AssertBodyContains(t, w, "Kundenwunsch")
}

func TestInvoice_CreateReversal_DraftFails(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("POST", "/api/v1/invoices/"+inv.ID.String()+"/reversal", map[string]any{
		"reason": "Should fail",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	// Draft invoices cannot be reversed
	testutil.AssertStatus(t, w, 409)
}

// ==========================================================================
// Partial Invoice (Teilrechnung)
// ==========================================================================

func TestInvoice_CreatePartial_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(inv.ID)

	req := testutil.NewJSONRequest("POST", "/api/v1/invoices/"+inv.ID.String()+"/partial", map[string]any{
		"percentage": 50,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, `"invoice_type":"partial"`)
	testutil.AssertBodyContains(t, w, `"total_net":5000,"total_vat":950,"total_gross":5950`)
}

func TestInvoice_CreatePartial_AllPartsAddUpToTheOrder(t *testing.T) {
	for _, discount := range []int64{0, 300, 1250, 5000} {
		for _, parts := range [][]int{{33, 33, 34}, {1, 99}, {15, 15, 15, 15, 40}, {50, 50}} {
			h := newTestHarness()
			inv := h.as("POST", "/api/v1/invoices", map[string]any{"customer_name": "Kunde", "customer_address": "Weg 1\n12345 Ort", "invoice_date": day(0), "due_date": day(14),
				"discount_pct": discount, "items": []map[string]any{
					{"description": "Festivalpaket", "quantity": 1, "unit": "Stk", "unit_price": 1234567, "vat_rate": 1900},
					{"description": "Kabel", "quantity": 7, "unit": "Stk", "unit_price": 1999, "vat_rate": 1900, "discount_pct": 1250},
					{"description": "Heft", "quantity": 3, "unit": "Stk", "unit_price": 333, "vat_rate": 700}}})
			testutil.AssertStatus(t, inv, 201)
			var created struct {
				Data domain.Invoice `json:"data"`
			}
			if err := json.Unmarshal(inv.Body.Bytes(), &created); err != nil {
				t.Fatal(err)
			}
			var net int64
			for _, percentage := range parts {
				w := h.as("POST", "/api/v1/invoices/"+created.Data.ID.String()+"/partial", map[string]any{"percentage": percentage})
				testutil.AssertStatus(t, w, 201)
				var partial struct {
					Data domain.Invoice `json:"data"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &partial); err != nil {
					t.Fatal(err)
				}
				net += partial.Data.TotalNet
			}
			if net != created.Data.TotalNet {
				t.Errorf("Rabatt %d, Teile %v: Summe %d, Auftrag %d", discount, parts, net, created.Data.TotalNet)
			}
		}
	}
}

func TestInvoice_CreatePartial_InvalidPercentage(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusDraft)

	req := testutil.NewJSONRequest("POST", "/api/v1/invoices/"+inv.ID.String()+"/partial", map[string]any{
		"percentage": 0,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	// percentage 0 is out of range -> error
	if w.Code == 201 {
		t.Errorf("expected error for percentage=0, got 201")
	}
}
