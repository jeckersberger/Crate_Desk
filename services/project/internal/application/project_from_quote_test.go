package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestQuotePlanQuantities(t *testing.T) {
	equipment := uuid.New()
	plan := func(body string) (string, error) {
		var position QuotePosition
		if err := json.Unmarshal([]byte(body), &position); err != nil {
			return "", err
		}
		result, notes, err := quotePlan(ProjectFromQuoteRequest{Positions: []QuotePosition{position}}, nil)
		if err != nil {
			return "", err
		}
		raw, _ := json.Marshal(result)
		return notes + string(raw), nil
	}
	for body, want := range map[string]string{
		`{"description":"Techniker","quantity":2.5,"unit":"Stunden"}`: "- 2,5 Stunden Techniker",
		`{"description":"Anfahrt","quantity":1,"unit":"Pauschale"}`:   `"quantity":1,`,
		`{"equipment_id":"` + equipment.String() + `","quantity":3}`:  `"quantity":3,`,
	} {
		if got, err := plan(body); err != nil || !strings.Contains(got, want) {
			t.Errorf("%s: %s %v", body, got, err)
		}
	}
	for _, body := range []string{
		`{"description":"x","quantity":0}`, `{"description":"x","quantity":0.000}`, `{"description":"x","quantity":-1}`, `{"description":"x"}`,
		`{"description":"x","quantity":1.2345}`, `{"description":"x","quantity":1e3}`, `{"description":"x","quantity":"viel"}`,
		`{"equipment_id":"` + equipment.String() + `","quantity":2.5}`,
	} {
		if got, err := plan(body); err == nil {
			t.Errorf("%s angenommen: %s", body, got)
		}
	}
}
