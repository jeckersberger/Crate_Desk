package httphandler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type companyStub struct {
	company *domain.PublicCompany
	err     error
}

func (s companyStub) PublicCompany(context.Context) (*domain.PublicCompany, error) {
	return s.company, s.err
}

func (s companyStub) ShopCompany(context.Context) (*domain.ShopCompany, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &domain.ShopCompany{PublicCompany: *s.company, Kleinunternehmer: true}, nil
}

func TestPublicCompany(t *testing.T) {
	for _, tc := range []struct {
		stub   companyStub
		status int
		body   string
	}{
		{companyStub{company: &domain.PublicCompany{Name: "Muster", Slug: "muster"}}, 200, `"slug":"muster"`},
		{companyStub{err: apperrors.ErrNotFound}, 200, `"data":null`},
		{companyStub{err: errors.New("db kaputt")}, 500, `"error"`},
	} {
		w := httptest.NewRecorder()
		httphandler.PublicCompany(tc.stub)(w, httptest.NewRequest(http.MethodGet, "/", nil))
		testutil.AssertStatus(t, w, tc.status)
		testutil.AssertBodyContains(t, w, tc.body)
		testutil.AssertBodyNotContains(t, w, "db kaputt")
	}
}
