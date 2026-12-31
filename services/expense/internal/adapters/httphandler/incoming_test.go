package httphandler_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// fakeIncomingRepo hält höchstens eine Rechnung im Speicher.
type fakeIncomingRepo struct {
	stored  *domain.IncomingInvoice
	adopted []*domain.Expense
}

func (r *fakeIncomingRepo) Create(_ context.Context, invoice *domain.IncomingInvoice) error {
	r.stored = invoice
	return nil
}
func (r *fakeIncomingRepo) List(context.Context, uuid.UUID, int, int) ([]*domain.IncomingInvoice, int64, error) {
	return []*domain.IncomingInvoice{r.stored}, 1, nil
}
func (r *fakeIncomingRepo) GetByID(_ context.Context, id, tenant uuid.UUID) (*domain.IncomingInvoice, error) {
	if r.stored == nil || r.stored.ID != id || r.stored.TenantID != tenant {
		return nil, apperrors.ErrNotFound
	}
	invoice := *r.stored
	return &invoice, nil
}
func (r *fakeIncomingRepo) GetContent(ctx context.Context, id, tenant uuid.UUID) (*domain.IncomingInvoice, error) {
	return r.GetByID(ctx, id, tenant)
}
func (r *fakeIncomingRepo) Adopt(_ context.Context, _, _ uuid.UUID, expenses []*domain.Expense) error {
	r.adopted = expenses
	for _, expense := range expenses {
		r.stored.ExpenseIDs = append(r.stored.ExpenseIDs, expense.ID)
	}
	return nil
}
func (r *fakeIncomingRepo) Delete(context.Context, uuid.UUID, uuid.UUID) error {
	r.stored = nil
	return nil
}

func (h *expenseHarness) sendInvoice(t *testing.T, role, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/expenses/e-invoices", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", role))
}

func TestIncomingInvoiceEndpoints(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "pkg", "common", "einvoice", "testdata", "ubl-rechnung.xml"))
	if err != nil {
		t.Fatal(err)
	}
	h := newExpenseHarness()
	testutil.AssertStatus(t, h.sendInvoice(t, "viewer", "r.xml", raw), http.StatusForbidden)
	w := h.sendInvoice(t, "manager", "r.xml", raw)
	testutil.AssertStatus(t, w, http.StatusCreated)
	testutil.AssertBodyContains(t, w, `"number":"L-2026-17"`)
	if strings.Contains(w.Body.String(), h.tenantID.String()) {
		t.Fatal("Antwort enthält die Firmenkennung")
	}
	path := "/api/v1/expenses/e-invoices/" + h.incoming.stored.ID.String()

	testutil.AssertStatus(t, h.call("GET", path+"/file", "viewer", nil), http.StatusForbidden)
	w = h.call("GET", path+"/file", "manager", nil)
	testutil.AssertStatus(t, w, http.StatusOK)
	if !bytes.Equal(w.Body.Bytes(), raw) || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("Download: %v", w.Header())
	}
	testutil.AssertStatus(t, h.call("POST", path+"/adopt", "viewer", map[string]any{}), http.StatusForbidden)
	testutil.AssertStatus(t, h.call("POST", path+"/adopt", "admin", map[string]any{"booking_account": "4900"}), http.StatusCreated)
	if len(h.incoming.adopted) != 2 || h.incoming.adopted[0].BookingAccount != "4900" || h.incoming.adopted[0].TenantID != h.tenantID {
		t.Fatalf("Übernahme: %+v", h.incoming.adopted)
	}
	testutil.AssertStatus(t, h.call("POST", path+"/adopt", "admin", map[string]any{}), http.StatusConflict)
	testutil.AssertStatus(t, h.call("DELETE", path, "admin", nil), http.StatusConflict)

	for name, test := range map[string]struct {
		content []byte
		status  int
	}{
		"externe Entität": {[]byte(`<!DOCTYPE x [<!ENTITY e SYSTEM "file:///etc/passwd">]><x>&e;</x>`), http.StatusUnprocessableEntity},
		"HTML":            {[]byte("<html><script>alert(1)</script></html>"), http.StatusUnprocessableEntity},
		"PDF ohne XML":    {[]byte("%PDF-1.7\nBeleg"), http.StatusUnprocessableEntity},
		"leer":            {nil, http.StatusBadRequest},
		"zu groß":         {make([]byte, domain.MaxReceiptBytes+1), http.StatusRequestEntityTooLarge},
	} {
		if w := h.sendInvoice(t, "admin", "x.xml", test.content); w.Code != test.status {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}
