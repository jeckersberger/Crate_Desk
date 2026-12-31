package httphandler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// ==========================================================================
// Quotes
// ==========================================================================

func TestQuote_Create_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/quotes", map[string]any{
		"customer_name":  "Angebotskunde",
		"customer_email": "angebot@test.de",
		"subject":        "PA-System Miete",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "AN-")
	testutil.AssertBodyContains(t, w, "Angebotskunde")
}

func TestQuote_Create_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/quotes", map[string]any{
		"customer_name": "Test",
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestQuote_Get_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)

	req := testutil.NewJSONRequest("GET", "/api/v1/quotes/"+q.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, q.QuoteNumber)
}

func TestQuote_Get_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/quotes/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 404)
}

func TestQuote_List_Success(t *testing.T) {
	h := newTestHarness()
	h.seedQuote(domain.QuoteStatusDraft)

	req := testutil.NewJSONRequest("GET", "/api/v1/quotes", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "meta")
}

func TestQuote_Update_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)

	req := testutil.NewJSONRequest("PUT", "/api/v1/quotes/"+q.ID.String(), map[string]any{
		"subject": "Neues Betreff",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Neues Betreff")
}

func TestQuote_Update_NotDraft(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusSent)

	req := testutil.NewJSONRequest("PUT", "/api/v1/quotes/"+q.ID.String(), map[string]any{
		"subject": "Should fail",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestQuote_Delete_DraftOnly(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/quotes/"+q.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestQuote_Delete_SentFails(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusSent)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/quotes/"+q.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestQuote_AddItem_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)

	req := testutil.NewJSONRequest("POST", "/api/v1/quotes/"+q.ID.String()+"/items", map[string]any{
		"description": "Mikrofon",
		"quantity":    4,
		"unit_price":  3000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Mikrofon")
}

func TestQuote_ListItems_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)

	// Seed a quote item
	qi := &domain.QuoteItem{
		ID:          uuid.New(),
		TenantID:    h.tenantID,
		QuoteID:     q.ID,
		Description: "Kabel",
		Quantity:    domain.Whole(10),
		Unit:        "Stück",
		UnitPrice:   500,
		Position:    1,
	}
	h.store.quoteItems[qi.ID] = *qi

	req := testutil.NewJSONRequest("GET", "/api/v1/quotes/"+q.ID.String()+"/items", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Kabel")
}

func TestQuote_RemoveItem_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)

	qi := &domain.QuoteItem{
		ID:       uuid.New(),
		TenantID: h.tenantID,
		QuoteID:  q.ID,
	}
	h.store.quoteItems[qi.ID] = *qi

	req := testutil.NewJSONRequest("DELETE", "/api/v1/quotes/"+q.ID.String()+"/items/"+qi.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestQuote_UpdateStatus_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)
	h.seedQuoteItem(q.ID)

	req := testutil.NewJSONRequest("PATCH", "/api/v1/quotes/"+q.ID.String()+"/status", map[string]any{
		"status": "sent",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "sent")
}

func TestQuote_UpdateStatus_EmptyStatus(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)

	req := testutil.NewJSONRequest("PATCH", "/api/v1/quotes/"+q.ID.String()+"/status", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestQuote_LinkProject(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusAccepted)
	h.store.quoteItems[uuid.New()] = domain.QuoteItem{ID: uuid.New(), TenantID: h.tenantID, QuoteID: q.ID, Description: "Ton", Quantity: domain.Whole(1), UnitPrice: 100, Unit: "Stück", Position: 1}
	send := func(method, path string, body any, want int) string {
		t.Helper()
		req := testutil.NewJSONRequest(method, "/api/v1/quotes/"+q.ID.String()+path, body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		w := h.do(req)
		testutil.AssertStatus(t, w, want)
		return w.Body.String()
	}
	send("POST", "/convert-to-invoice", nil, 201)
	project := uuid.New()
	send("PATCH", "/project", map[string]any{}, 400)
	for range 2 { // Wiederholen ändert nichts.
		if body := send("PATCH", "/project", map[string]any{"project_id": project}, 200); !strings.Contains(body, project.String()) {
			t.Fatalf("project missing: %s", body)
		}
	}
	send("PATCH", "/project", map[string]any{"project_id": uuid.New()}, 409)
	invoiceID := *h.store.quotes[q.ID].ConvertedInvoiceID
	if linked := h.store.invoices[invoiceID].ProjectID; linked == nil || *linked != project {
		t.Fatal("the invoice draft must follow the project")
	}

	q = h.seedQuote(domain.QuoteStatusSent)
	send("PATCH", "/project", map[string]any{"project_id": project}, 409)
}

func TestQuote_ConvertToInvoice_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusAccepted)

	// Seed a quote item so the invoice has items
	qi := &domain.QuoteItem{
		ID:          uuid.New(),
		TenantID:    h.tenantID,
		QuoteID:     q.ID,
		Description: "Lautsprecher",
		Quantity:    domain.Whole(2),
		UnitPrice:   10000,
		Unit:        "Stück",
		Position:    1,
	}
	h.store.quoteItems[qi.ID] = *qi

	req := testutil.NewJSONRequest("POST", "/api/v1/quotes/"+q.ID.String()+"/convert-to-invoice", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, `"status":"draft"`)
	testutil.AssertBodyContains(t, w, q.ID.String())
}

// ==========================================================================
// Portal (Public, no auth)
// ==========================================================================

func TestPortal_GetPublicQuote_Success(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusSent)
	q.PublicToken = token("test-portal-token-123")
	h.store.quotes[q.ID] = *q

	req := testutil.NewJSONRequest("GET", "/api/v1/public/quotes/"+token("test-portal-token-123"), nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "quote")
}

func TestPortal_GetPublicQuote_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/public/quotes/nonexistent-token", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 404)
}

func TestPortal_RespondToQuote_Accept(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusSent)
	q.PublicToken = token("respond-token-abc")
	h.store.quotes[q.ID] = *q

	req := testutil.NewJSONRequest("POST", "/api/v1/public/quotes/"+token("respond-token-abc")+"/respond", map[string]any{
		"response": "accepted",
		"message":  "Looks good",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestPortal_RespondToQuote_InvalidResponse(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusSent)
	q.PublicToken = token("respond-token-bad")
	h.store.quotes[q.ID] = *q

	req := testutil.NewJSONRequest("POST", "/api/v1/public/quotes/"+token("respond-token-bad")+"/respond", map[string]any{
		"response": "maybe",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestDepositRoutesAreForManagement(t *testing.T) {
	h := newHarness(false)
	path := "/api/v1/invoices/deposits/" + uuid.NewString() + "/movements"
	if w := h.as(http.MethodPost, path, map[string]any{"kind": "refund", "amount": 100}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Art der Buchung") {
		t.Fatalf("unbekannte Art: %d %s", w.Code, w.Body)
	}
	if w := h.as(http.MethodPost, "/api/v1/invoices/deposits", map[string]any{"project_id": uuid.New(), "amount": 0}); w.Code != http.StatusBadRequest {
		t.Fatalf("ohne Betrag: %d %s", w.Code, w.Body)
	}
}
