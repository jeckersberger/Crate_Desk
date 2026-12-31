package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type returnsStub struct {
	tokens map[uuid.UUID]string
	byUser map[string][]domain.OverdueReturn
}

func (s returnsStub) ReadTokens(context.Context) (map[uuid.UUID]string, error) { return s.tokens, nil }

func (s returnsStub) OverdueReturns(_ context.Context, token string) ([]domain.OverdueReturn, error) {
	if token == "gestört" {
		return nil, errors.New("Lager nicht erreichbar")
	}
	return s.byUser[token], nil
}

func TestReturnsAreSummedUpPerCompanyAndDay(t *testing.T) {
	late, fine, broken, party, fair := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	stub := returnsStub{tokens: map[uuid.UUID]string{late: "spät", fine: "ok", broken: "gestört"}, byUser: map[string][]domain.OverdueReturn{"spät": {
		{ProjectID: party, ProjectName: "Stadtfest", Quantity: 2}, {ProjectID: party, ProjectName: "Stadtfest", Quantity: 1}, {ProjectID: fair, ProjectName: "Messe", Quantity: 1},
	}}}
	reminder := NewReturnsReminder(stub, stub)
	first, err := reminder.Daily(context.Background(), "2026-05-01")
	if err == nil {
		t.Fatal("die gestörte Firma muss wiederholt werden")
	}
	if len(first) != 1 || first[0].TenantID != late || first[0].UserID != nil || first[0].Title != "Rückgabe überfällig: 4 Geräte" || first[0].Text != "Noch nicht zurück: Stadtfest, Messe" {
		t.Fatalf("%+v", first)
	}
	again, _ := reminder.Daily(context.Background(), "2026-05-01")
	next, _ := reminder.Daily(context.Background(), "2026-05-02")
	if again[0].ID != first[0].ID || next[0].ID == first[0].ID {
		t.Fatal("eine Kennung je Firma und Tag erwartet")
	}
}
