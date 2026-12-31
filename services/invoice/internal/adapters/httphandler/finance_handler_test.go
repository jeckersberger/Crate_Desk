package httphandler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// ==========================================================================
// Dunning (Mahnwesen)
// ==========================================================================

func TestDunning_ListOverdue_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/dunning/overdue", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
}

func TestDunning_ListOverdue_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/dunning/overdue", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestDunning_SendReminder_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusSent)

	req := testutil.NewJSONRequest("POST", "/api/v1/dunning/send-reminder", map[string]any{
		"invoice_id": inv.ID.String(),
		"level":      "reminder",
		"notes":      "Erste Erinnerung",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "reminder")
}

func TestDunning_ListEntries_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusOverdue)

	req := testutil.NewJSONRequest("GET", "/api/v1/dunning/entries/"+inv.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestDunning_GetConfig_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/dunning/config", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	// Returns default config even if none exists
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "reminder_days")
}

func TestDunning_UpdateConfig_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("PUT", "/api/v1/dunning/config", map[string]any{
		"reminder_days": 5,
		"dunning1_days": 10,
		"auto_send":     true,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestDunning_RunCheck_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/dunning/check", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// ==========================================================================
// Banking
// ==========================================================================

func TestBanking_Import_EmptyBody(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/banking/import", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	// Empty body should fail
	testutil.AssertStatus(t, w, 400)
}

func TestBanking_AutoMatch_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/banking/auto-match", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "matched")
}

func TestBanking_AutoMatch_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/banking/auto-match", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestBanking_ConfirmMatch_Success(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusSent)

	// Seed a bank transaction
	txID := uuid.New()
	h.store.bank[txID] = domain.BankTransaction{
		ID:              txID,
		TenantID:        h.tenantID,
		Amount:          inv.TotalGross,
		Currency:        "EUR",
		BookingDate:     day(-2),
		Reference:       inv.InvoiceNumber,
		MatchConfidence: "none",
	}

	req := testutil.NewJSONRequest("POST", "/api/v1/banking/confirm-match", map[string]any{
		"transaction_id": txID.String(),
		"invoice_id":     inv.ID.String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "confirmed")
}

func TestBanking_ListTransactions_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/banking/transactions", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestBanking_ListTransactions_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/banking/transactions", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

// Derselbe Zahlungseingang kommt erst als CSV, dann als CAMT mit anderem Text.
func TestBanking_Import_OtherFormat(t *testing.T) {
	h := newTestHarness()
	send := func(query, body string) application.ImportResult {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/banking/import"+query, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		w := h.do(req)
		testutil.AssertStatus(t, w, http.StatusCreated)
		var reply struct{ Data application.ImportResult }
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		return reply.Data
	}
	camt := `<Document><BkToCstmrStmt><Stmt><Ntry><Amt Ccy="EUR">100.00</Amt><CdtDbtInd>CRDT</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>2026-05-02</Dt></BookgDt><NtryDtls><TxDtls><RltdPties><Dbtr><Nm>%s</Nm></Dbtr></RltdPties></TxDtls></NtryDtls></Ntry></Stmt></BkToCstmrStmt></Document>`
	if got := send("", "Buchungstag;Betrag;Name\n02.05.2026;100,00;Eventhaus Nord\n"); got.Imported != 1 {
		t.Fatalf("%+v", got)
	}
	if got := send("", fmt.Sprintf(camt, "EVENTHAUS GmbH")); got.Imported != 0 || got.Duplicates != 1 {
		t.Fatalf("gleiche Zahlung nicht erkannt: %+v", got)
	}
	other := fmt.Sprintf(camt, "Schmidt")
	if got := send("", other); got.Imported != 0 || len(got.Suspected) != 1 {
		t.Fatalf("fragliche Zahlung nicht gemeldet: %+v", got)
	}
	if got := send("?force=true", other); got.Imported != 1 {
		t.Fatalf("Bestätigung ohne Wirkung: %+v", got)
	}
	if got := send("?force=true", other); got.Imported != 0 || got.Duplicates != 1 {
		t.Fatalf("zweimal übernommen: %+v", got)
	}
}
