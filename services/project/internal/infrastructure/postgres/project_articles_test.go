package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func (f *creationFixture) kind(pieces int) uuid.UUID {
	id := uuid.New()
	for range pieces {
		f.stock.types[id] = append(f.stock.types[id], f.equipment(1))
	}
	return id
}

func articleRequest(quantity json.Number, article domain.ArticleRef) application.ProjectFromQuoteRequest {
	return application.ProjectFromQuoteRequest{QuoteID: uuid.New(), Name: "Webshop", StartDate: "2026-07-01", EndDate: "2026-07-02",
		Positions: []application.QuotePosition{{Description: "Movinghead, Miete", Quantity: quantity, Article: &article}}}
}

func TestQuoteArticleBecomesConcreteItems(t *testing.T) {
	f, ctx := creationTest(t), context.Background()
	kind := f.kind(5)
	article := domain.ArticleRef{Kind: domain.ArticleType, ID: kind}
	busy, named := f.stock.types[kind][0], f.stock.types[kind][1]
	f.reservation(t, busy, 1, "2026-07-01", "2026-07-02")

	// One item is ordered by name after the type: the type must leave it alone.
	request := articleRequest("3", article)
	request.Positions = append(request.Positions, application.QuotePosition{Description: "Kopf 2", EquipmentID: &named, Quantity: "1"})
	result, err := f.service.CreateFromQuote(ctx, f.caller, request)
	if err != nil || len(result.Reservations) != 4 || len(result.Shortages)+len(result.Unmatched) != 0 {
		t.Fatalf("zugeteilt: %+v %v", result, err)
	}
	seen := map[uuid.UUID]bool{}
	for _, r := range result.Reservations {
		if seen[r.EquipmentID] || r.EquipmentID == busy || r.Quantity != 1 {
			t.Fatalf("falsches Gerät: %+v", result.Reservations)
		}
		seen[r.EquipmentID] = true
	}
	again, err := f.service.CreateFromQuote(ctx, f.caller, request)
	if err != nil || again.Created || again.Project.ID != result.Project.ID || len(again.Reservations) != 4 {
		t.Fatalf("Wiederholung: %+v %v", again, err)
	}

	short := articleRequest("2", article)
	short.StartDate, short.EndDate = "2026-07-02", "2026-07-03"
	result, err = f.service.CreateFromQuote(ctx, f.caller, short)
	if err != nil || len(result.Reservations) != 0 || len(result.Unmatched) != 1 || result.Unmatched[0].Quantity != "2" || !strings.Contains(result.Project.Notes, "Movinghead (nicht frei)") {
		t.Fatalf("Fehlmenge: %+v %v", result, err)
	}
	gone, err := f.service.CreateFromQuote(ctx, f.caller, articleRequest("1", domain.ArticleRef{Kind: domain.ArticleSet, ID: uuid.New()}))
	if err != nil || len(gone.Unmatched) != 1 || gone.Unmatched[0].Description != "Movinghead, Miete" {
		t.Fatalf("gelöschtes Set: %+v %v", gone, err)
	}
	for _, bad := range []application.ProjectFromQuoteRequest{articleRequest("1.5", article), articleRequest("1", domain.ArticleRef{Kind: "alles", ID: kind})} {
		if _, err := f.service.CreateFromQuote(ctx, f.caller, bad); err == nil {
			t.Fatalf("angenommen: %+v", bad.Positions)
		}
	}
}

// Quotes accepted at the same time must share the items instead of all planning
// the first free one.
func TestParallelQuotesShareTheItemsOfAType(t *testing.T) {
	f, ctx := creationTest(t), context.Background()
	article := domain.ArticleRef{Kind: domain.ArticleType, ID: f.kind(5)}
	var wait sync.WaitGroup
	results, failures := make([]*application.CreationResponse, 3), make([]error, 3)
	for i := range results {
		wait.Add(1)
		go func() {
			defer wait.Done()
			results[i], failures[i] = f.service.CreateFromQuote(ctx, f.caller, articleRequest("2", article))
		}()
	}
	wait.Wait()
	reserved, missing := 0, ""
	for i, result := range results {
		if failures[i] != nil {
			t.Fatal(failures[i])
		}
		reserved += len(result.Reservations)
		for _, u := range result.Unmatched {
			missing += fmt.Sprint(u.Quantity)
		}
		if len(result.Shortages) != 0 {
			t.Fatalf("dasselbe Gerät zweimal geplant: %+v", result.Shortages)
		}
	}
	if reserved != 5 || missing != "1" {
		t.Fatalf("reserviert %d, fehlt %q", reserved, missing)
	}
}
