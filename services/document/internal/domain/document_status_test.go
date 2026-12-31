package domain

import "testing"

func TestDocumentStatusTransitions(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"draft", "generated", true}, {"generated", "sent", true}, {"sent", "signed", true}, {"signed", "archived", true},
		{"draft", "signed", false}, {"archived", "draft", false}, {"sent", "draft", false}, {"draft", "unbekannt", false},
	} {
		if got := CanChangeStatus(tc.from, tc.to); got != tc.want {
			t.Errorf("%s -> %s: got %v", tc.from, tc.to, got)
		}
	}
}
