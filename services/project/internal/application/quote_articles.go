package application

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// maxQuoteArticles is what the stock service answers at once.
const maxQuoteArticles = 50

func (p QuotePosition) hasArticle() bool { return p.Article != nil }

// allocate chooses the concrete items for the articles of a quote: a type
// becomes some of its free items, a set its contents. What is not free is
// reported by name.
func (s *ProjectCreationService) allocate(ctx context.Context, caller Caller, req ProjectFromQuoteRequest, from, until string) (map[int]domain.ArticleAnswer, error) {
	type demand struct {
		domain.ArticleLine
		position int // -1: only keeps the item from being given to another position
	}
	var articles, items []demand
	for i, position := range req.Positions {
		quantity, err := strconv.Atoi(position.Quantity.String())
		whole := err == nil && quantity > 0
		switch {
		case position.hasArticle():
			if !position.Article.Valid() || !whole {
				return nil, invalidProject(fmt.Sprintf("Position %d: Geräte und Sets brauchen einen gültigen Artikel und eine ganze Zahl als Menge", i+1))
			}
			articles = append(articles, demand{domain.ArticleLine{ArticleRef: *position.Article, Quantity: quantity}, i})
		case position.EquipmentID != nil && *position.EquipmentID != uuid.Nil && whole:
			items = append(items, demand{domain.ArticleLine{ArticleRef: domain.ArticleRef{Kind: domain.ArticleDevice, ID: *position.EquipmentID}, Quantity: quantity}, -1})
		}
	}
	if len(articles) > maxQuoteArticles {
		return nil, invalidProject(fmt.Sprintf("Höchstens %d Geräte und Sets je Angebot können automatisch zugeteilt werden", maxQuoteArticles))
	}
	// Named items first: a type must not take what another position needs.
	demands := append(items[:min(len(items), maxQuoteArticles-len(articles))], articles...)
	order := map[string]int{domain.ArticleDevice: 0, domain.ArticleSet: 1, domain.ArticleType: 2}
	slices.SortStableFunc(demands, func(a, b demand) int { return order[a.Kind] - order[b.Kind] })
	lines := make([]domain.ArticleLine, len(demands))
	for i, demand := range demands {
		lines[i] = demand.ArticleLine
	}
	answers, err := s.stock.Allocate(ctx, caller.Auth, from, until, lines)
	if err != nil {
		return nil, err
	}
	if len(answers) != len(lines) {
		return nil, apperrors.New("ALLOCATION_INVALID", "Die Geräte konnten nicht zugeteilt werden. Bitte erneut versuchen.", http.StatusBadGateway)
	}
	result := map[int]domain.ArticleAnswer{}
	for i, demand := range demands {
		if demand.position >= 0 {
			result[demand.position] = answers[i]
		}
	}
	return result, nil
}

func articleMaterial(quote uuid.UUID, position int, answer domain.ArticleAnswer) []domain.PlannedMaterial {
	result := []domain.PlannedMaterial{}
	for i, item := range answer.Allocations {
		if item.Quantity > 0 {
			result = append(result, domain.PlannedMaterial{ID: uuid.NewSHA1(quote, []byte(fmt.Sprintf("%d/%d", position, i))),
				EquipmentID: item.EquipmentID, Quantity: item.Quantity})
		}
	}
	return result
}
