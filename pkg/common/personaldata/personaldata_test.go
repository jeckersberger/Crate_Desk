package personaldata

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

type fakeStore struct {
	tenant  uuid.UUID
	subject Subject
}

func (s *fakeStore) Preview(_ context.Context, tenant uuid.UUID, subject Subject) (Overview, error) {
	s.tenant, s.subject = tenant, subject
	return Overview{}, nil
}
func (s *fakeStore) Anonymize(context.Context, uuid.UUID, Subject) error { return ErrOpenItems }

func TestRoutes(t *testing.T) {
	store, router, tenant, id := &fakeStore{}, chi.NewRouter(), uuid.New(), uuid.NewString()
	router.Group(func(r chi.Router) {
		r.Use(testutil.TestJWTMiddleware())
		Routes("/api/v1/projects", store)(r)
	})
	call := func(role, step, body string) (int, string) {
		request := httptest.NewRequest("POST", "/api/v1/projects/personal-data/"+step, strings.NewReader(body))
		if role != "" {
			request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "a@test.example", role))
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.String()
	}
	valid := `{"customer_id":"` + id + `"}`
	for role, want := range map[string]int{"": 401, "viewer": 403, "user": 403, "manager": 403, "admin": 200} {
		if code, answer := call(role, "preview", valid); code != want {
			t.Errorf("%q: %d %s", role, code, answer)
		}
	}
	if store.tenant != tenant || store.subject.CustomerID.String() != id {
		t.Errorf("Firma oder Person falsch: %+v", store)
	}
	if _, answer := call("admin", "preview", valid); !strings.Contains(answer, `"open":[]`) || !strings.Contains(answer, `"keeps":[]`) {
		t.Errorf("leere Listen fehlen: %s", answer)
	}
	if code, _ := call("admin", "anonymize", valid); code != 409 {
		t.Errorf("offene Vorgänge: %d", code)
	}
	for _, body := range []string{``, `{}`, `{"contact":{"name":"A"}}`, `{"customer_id":"` + id + `","contact":{"name":" "}}`, `{"customer_id":"` + id + `","user_id":"` + id + `"}`, `{"customer_id":"x"}`} {
		if code, _ := call("admin", "anonymize", body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
}

func TestSameName(t *testing.T) {
	for typed, want := range map[string]bool{"Max Muster": true, "  Max   Muster ": true, "max muster": false, "Max": false, "": false} {
		if SameName(typed, "Max  Muster") != want {
			t.Errorf("%q", typed)
		}
	}
	if SameName("", " ") {
		t.Error("leerer Name bestätigt")
	}
}
