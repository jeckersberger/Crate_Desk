package httphandler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/doctext"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

type fakeReading struct {
	lines  []string
	err    error
	vendor *domain.Expense
}

func (f *fakeReading) read(context.Context, []byte) (doctext.Document, error) {
	var doc doctext.Document
	for _, line := range f.lines {
		doc.Lines = append(doc.Lines, doctext.Line{Text: line})
	}
	return doc, f.err
}

func (f *fakeReading) LastFromVendor(context.Context, uuid.UUID, string, string, string) (*domain.Expense, error) {
	return f.vendor, nil
}

func (h *expenseHarness) readReceipt(t *testing.T, role string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "beleg.pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/expenses/read-receipt", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", role))
}

func TestReadReceipt(t *testing.T) {
	pdf := append([]byte("%PDF-1.7\n"), make([]byte, 5<<20)...)
	h := newExpenseHarness()
	h.expRepo.createFn = func(context.Context, *domain.Expense) error {
		t.Error("beim Lesen wird nichts gespeichert")
		return nil
	}
	h.reading.lines = []string{"Musterhandel", "Rechnungsnummer: 4711", "Rechnungsdatum: 03.12.2026", "Rechnungsbetrag 119,00 EUR"}
	type answer struct {
		Data struct {
			Amount        int64    `json:"amount"`
			ReceiptNumber string   `json:"receipt_number"`
			Vendor        string   `json:"vendor"`
			Unsure        []string `json:"unsure"`
			KnownVendor   bool     `json:"known_vendor"`
			CategoryID    string   `json:"category_id"`
			DuplicateID   string   `json:"duplicate_id"`
		} `json:"data"`
	}
	read := func() (a answer) {
		w := h.readReceipt(t, "manager", pdf)
		testutil.AssertStatus(t, w, http.StatusOK)
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	first := read()
	if first.Data.Amount != 11900 || first.Data.ReceiptNumber != "4711" || first.Data.KnownVendor || first.Data.DuplicateID != "" {
		t.Fatalf("%+v", first)
	}

	// Beim zweiten Beleg desselben Lieferanten sind Name und Kategorie bekannt.
	category, duplicate := uuid.New(), uuid.New()
	h.reading.vendor = &domain.Expense{Vendor: "Musterhandel GmbH", CategoryID: &category}
	h.expRepo.listFn = func(_ context.Context, tenant uuid.UUID, _ domain.ExpenseFilter) ([]*domain.Expense, int64, error) {
		if tenant != h.tenantID {
			t.Error("fremde Firma durchsucht")
		}
		return []*domain.Expense{{ID: uuid.New(), Amount: 11900, Status: domain.StatusCancelled}, {ID: duplicate, Amount: 11900, Status: domain.StatusApproved}}, 2, nil
	}
	second := read()
	if !second.Data.KnownVendor || second.Data.Vendor != "Musterhandel GmbH" || second.Data.CategoryID != category.String() || second.Data.DuplicateID != duplicate.String() {
		t.Fatalf("%+v", second)
	}
	for _, field := range second.Data.Unsure {
		if field == "vendor" {
			t.Error("bekannter Lieferant bleibt markiert")
		}
	}
}

func TestReadReceiptRefusals(t *testing.T) {
	pdf := []byte("%PDF-1.7\n")
	for name, test := range map[string]struct {
		role    string
		content []byte
		err     error
		status  int
	}{
		"falsche Rolle":       {"user", pdf, nil, http.StatusForbidden},
		"falscher Dateityp":   {"admin", []byte("<html>"), nil, http.StatusUnsupportedMediaType},
		"zu groß":             {"admin", append(pdf, make([]byte, 11<<20)...), nil, http.StatusRequestEntityTooLarge},
		"kein Text":           {"admin", pdf, nil, http.StatusUnprocessableEntity},
		"unleserlich":         {"admin", pdf, doctext.ErrUnreadable, http.StatusUnprocessableEntity},
		"Texterkennung fehlt": {"admin", pdf, doctext.ErrUnavailable, http.StatusServiceUnavailable},
	} {
		h := newExpenseHarness()
		h.reading.err = test.err
		if w := h.readReceipt(t, test.role, test.content); w.Code != test.status {
			t.Errorf("%s: Status %d, erwartet %d", name, w.Code, test.status)
		}
	}
}

func TestUnsureExpenseCannotBeApproved(t *testing.T) {
	h := newExpenseHarness()
	stored := &domain.Expense{Status: domain.StatusPending, Amount: 100, ReviewFields: []string{"amount"}}
	h.expRepo.getByIDFn = func(context.Context, uuid.UUID, uuid.UUID) (*domain.Expense, error) {
		copied := *stored
		return &copied, nil
	}
	path := "/api/v1/expenses/" + uuid.NewString()
	testutil.AssertStatus(t, h.call(http.MethodPatch, path+"/approve", "admin", nil), http.StatusConflict)
	stored.ReviewFields = nil
	testutil.AssertStatus(t, h.call(http.MethodPatch, path+"/approve", "admin", nil), http.StatusOK)
	body := map[string]any{"description": "x", "amount": 100, "review_fields": []string{"status"}}
	testutil.AssertStatus(t, h.call(http.MethodPost, "/api/v1/expenses", "admin", body), http.StatusBadRequest)
}
