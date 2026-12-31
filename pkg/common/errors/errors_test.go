package errors

import (
	stderrors "errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Domain errors carry a technical English text. The user must get the reason in
// German with a matching status, never the generic internal error.
func TestHandleErrorExplainsDomainErrors(t *testing.T) {
	cases := []struct {
		text, want string
		status     int
	}{
		{"project not found", "nicht gefunden", http.StatusNotFound},
		{"invalid status transition", "Statuswechsel", http.StatusConflict},
		{"equipment ist im gewählten Zeitraum bereits einem anderen Projekt zugewiesen", "bereits einem anderen Projekt", http.StatusConflict},
		{"no pricing available for this equipment", "kein Preis", http.StatusConflict},
		{"device already registered for this tenant", "bereits registriert", http.StatusConflict},
		{"warehouse transfer already completed or cancelled", "bereits abgeschlossen", http.StatusConflict},
		{"source and target warehouse must be different", "verschieden", http.StatusBadRequest},
		{"warehouse_id is required", "Lager wählen", http.StatusBadRequest},
		{"at least one item is required", "mindestens ein Gerät", http.StatusBadRequest},
		{"flightcase name must not be empty", "Name ist erforderlich", http.StatusBadRequest},
		{"quantity must be at least 1", "mindestens 1", http.StatusBadRequest},
		{"quantity_total must be at least 1", "mindestens 1", http.StatusBadRequest},
		{"title is required", "Titel", http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		HandleError(rec, fmt.Errorf("wrapped: %w", stderrors.New(c.text)))
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%q: got %d %s", c.text, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleErrorHidesUnknownCauses(t *testing.T) {
	rec := httptest.NewRecorder()
	HandleError(rec, stderrors.New("dial tcp 10.0.0.1: connection refused"))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "10.0.0.1") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestIsMatchesWrappedErrorsByCode(t *testing.T) {
	if !Is(fmt.Errorf("get config: %w", Wrap(ErrNotFound, "x")), ErrNotFound) {
		t.Error("wrapped not-found error was not recognised")
	}
	if Is(stderrors.New("not found"), ErrNotFound) || Is(ErrConflict, ErrNotFound) {
		t.Error("unrelated error was recognised as not found")
	}
}
