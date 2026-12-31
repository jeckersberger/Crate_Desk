package httphandler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

type overviewStub struct{ tenant uuid.UUID }

func (s *overviewStub) Overview(_ context.Context, tenant uuid.UUID) ([]domain.ProjectOverview, error) {
	s.tenant = tenant
	return []domain.ProjectOverview{{Name: "Stadtfest"}}, nil
}

func (s *overviewStub) Counts(_ context.Context, tenant uuid.UUID) (domain.ProjectCounts, error) {
	s.tenant = tenant
	return domain.ProjectCounts{Current: 2, All: 5}, nil
}

// The full router is used because /projects/{id} must not swallow the path.
func TestProjectOverviewRoute(t *testing.T) {
	stub, tenant := &overviewStub{}, uuid.New()
	pass := func(next http.Handler) http.Handler { return next }
	router := httphandler.NewRouter(httphandler.NewProjectHandler(nil, zerolog.Nop(), nil), httphandler.NewPacklistHandler(nil, zerolog.Nop()), httphandler.NewReservationHandler(nil, zerolog.Nop()),
		nil, nil, testutil.TestJWTMiddleware(), pass, pass, pass, httphandler.ProjectOverviewRoutes(stub))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, testutil.WithAuth(testutil.NewJSONRequest(http.MethodGet, "/api/v1/projects/overview", nil), uuid.New(), tenant, "x@example.test", "viewer"))
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Stadtfest")
	if stub.tenant != tenant {
		t.Fatal("tenant not taken from the token")
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, testutil.WithAuth(testutil.NewJSONRequest(http.MethodGet, "/api/v1/projects/counts", nil), uuid.New(), tenant, "x@example.test", "viewer"))
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, `"current":2`)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, testutil.NewJSONRequest(http.MethodGet, "/api/v1/projects/overview", nil))
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}
