package httphandler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

type updateSearchStub struct{ checks int }

func (*updateSearchStub) Status() application.UpdateStatus { return application.UpdateStatus{} }
func (s *updateSearchStub) Check(context.Context) application.UpdateStatus {
	s.checks++
	return application.UpdateStatus{}
}

func TestUpdateSearchIsForAdministrators(t *testing.T) {
	search := &updateSearchStub{}
	handler := NewUpdateHandler(search)
	for role, status := range map[string]int{"": 401, "user": 403, "manager": 403, "viewer": 403, "admin": 200} {
		for _, call := range []http.HandlerFunc{handler.Status, handler.Check} {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/system/update/check", nil)
			if role != "" {
				request = request.WithContext(middleware.WithClaims(request.Context(), &middleware.Claims{UserID: uuid.New(), TenantID: uuid.New(), Role: role}))
			}
			answer := httptest.NewRecorder()
			call(answer, request)
			if answer.Code != status {
				t.Errorf("role %q: %d", role, answer.Code)
			}
		}
	}
	if search.checks != 1 {
		t.Errorf("searched %d times", search.checks)
	}
}
