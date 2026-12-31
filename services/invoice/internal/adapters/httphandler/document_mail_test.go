package httphandler_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func TestOrderConfirmationGoesToTheCustomerOnRequest(t *testing.T) {
	h := newHarness(true)
	quote := h.seedQuote(domain.QuoteStatusAccepted)
	h.seedQuoteItem(quote.ID)
	var answer struct{ Data domain.BusinessDocument }
	decodeInto(t, h.as("POST", "/api/v1/invoices/documents", map[string]any{"kind": "order_confirmation", "quote_id": quote.ID, "request_id": uuid.New()}), http.StatusCreated, &answer)
	if len(h.mailer.sent) != 0 || answer.Data.SentAt != nil {
		t.Fatal("ohne Klick darf nichts verschickt werden")
	}
	send := func(role string, tenant uuid.UUID) *httptest.ResponseRecorder {
		req := testutil.NewJSONRequest("POST", "/api/v1/invoices/documents/"+answer.Data.ID.String()+"/send", nil)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "x@test.de", role))
		return h.do(req)
	}
	for _, role := range []string{"viewer", "user"} {
		testutil.AssertStatus(t, send(role, h.tenantID), http.StatusForbidden)
	}
	testutil.AssertStatus(t, send("admin", uuid.New()), http.StatusNotFound)
	h.mailer.err = errors.New("Mailserver nicht erreichbar")
	testutil.AssertStatus(t, send("admin", h.tenantID), http.StatusInternalServerError)
	h.mailer.err = nil
	if h.store.layouts.documents[answer.Data.ID].SentAt != nil {
		t.Fatal("ein gescheiterter Versand gilt nicht als verschickt")
	}
	decodeInto(t, send("manager", h.tenantID), http.StatusOK, &answer)
	if len(h.mailer.sent) != 1 || h.mailer.sent[0].To != quote.CustomerEmail || len(h.mailer.sent[0].Attachments) != 1 ||
		h.mailer.sent[0].Attachments[0].Filename != answer.Data.Number+".pdf" || answer.Data.SentTo != quote.CustomerEmail {
		t.Fatalf("%+v %+v", h.mailer.sent, answer.Data)
	}
	stored := h.store.quotes[quote.ID]
	stored.CustomerEmail = ""
	h.store.quotes[quote.ID] = stored
	testutil.AssertStatus(t, send("admin", h.tenantID), http.StatusBadRequest)
}
