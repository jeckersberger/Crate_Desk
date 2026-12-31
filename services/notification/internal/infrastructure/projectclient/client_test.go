package projectclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func TestNameOnlyForVisibleProjectsOfTheTenant(t *testing.T) {
	tenant, project := uuid.New(), uuid.New()
	for _, test := range []struct {
		name         string
		status       int
		answerTenant uuid.UUID
		want         int
	}{
		{"visible", 200, tenant, 0}, {"other tenant", 200, uuid.New(), 404}, {"missing", 404, tenant, 404}, {"no access", 403, tenant, 404}, {"outage", 500, tenant, 503},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer x" {
					t.Error("caller's token not forwarded")
				}
				w.WriteHeader(test.status)
				fmt.Fprintf(w, `{"data":{"id":%q,"tenant_id":%q,"name":"Sommerfest"}}`, project, test.answerTenant)
			}))
			defer server.Close()
			name, err := New(server.URL+"/").Name(context.Background(), "Bearer x", tenant, project)
			var appErr *apperrors.AppError
			if test.want == 0 && (err != nil || name != "Sommerfest") || test.want != 0 && (!errors.As(err, &appErr) || appErr.HTTPStatus != test.want) {
				t.Fatalf("%q, %v", name, err)
			}
		})
	}
}
