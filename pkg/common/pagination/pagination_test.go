package pagination

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestParseIDsAcceptsOnePageOfValidIDs(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	many := strings.TrimSuffix(strings.Repeat(a+",", maxPerPage+1), ",")
	for query, want := range map[string]int{"": -1, "ids=" + a: 1, "ids=" + a + "," + b: 2, "ids=": 0, "ids=" + a + ",": 0, "ids=x": 0, "ids=" + many: 0} {
		ids, err := ParseIDs(httptest.NewRequest("GET", "/?"+query, nil))
		switch {
		case want == -1 && (ids != nil || err != nil), want == 0 && err == nil, want > 0 && (err != nil || len(ids) != want):
			t.Errorf("%.60q: %d ids, %v", query, len(ids), err)
		}
	}
}
