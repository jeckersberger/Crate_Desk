package application

import (
	"context"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const maxShopLines = 50

// ShopStore keeps the offer of the web shop.
type ShopStore interface {
	Items(ctx context.Context, tenant uuid.UUID, filter domain.ShopFilter) ([]domain.ShopStaffItem, int64, error)
	Categories(ctx context.Context, tenant uuid.UUID) ([]domain.ShopCategory, error)
	Needs(ctx context.Context, tenant uuid.UUID, refs []domain.ShopRef, public bool) (map[domain.ShopRef]domain.ShopNeed, error)
	Suggestions(ctx context.Context, tenant uuid.UUID, ref domain.ShopRef) ([]domain.ShopSuggestion, error)
	Free(ctx context.Context, tenant uuid.UUID, demands []domain.ShopDemand, from, to time.Time) (map[uuid.UUID]int64, error)
	Change(ctx context.Context, tenant, actor uuid.UUID, change domain.ShopChange) error
}

// ShopService answers the customer-service, which runs the public shop, and the
// staff overview of what is offered. Quote does not depend on the public shop:
// with Accepted it prices, checks and allocates any article of the company.
type ShopService struct {
	store   ShopStore
	pricing *PricingService
}

func NewShopService(store ShopStore, pricing *PricingService) *ShopService {
	return &ShopService{store: store, pricing: pricing}
}

type ShopLineRequest struct {
	domain.ShopRef
	Quantity int `json:"quantity"`
}

// ShopQuoteRequest prices and checks positions for one period.
type ShopQuoteRequest struct {
	TenantID  uuid.UUID         `json:"tenant_id"`
	StartDate string            `json:"start_date"`
	EndDate   string            `json:"end_date"`
	Lines     []ShopLineRequest `json:"lines"`
	// Separate looks at every line on its own (catalogue). Otherwise the lines
	// share the stock (cart).
	Separate bool `json:"separate"`
	// Accepted includes items that have left the shop since the order was placed
	// and answers with the concrete items for the project.
	Accepted bool `json:"accepted"`
}

// ShopQuotedLine answers the line at the same position. Available never exceeds
// the requested quantity, so the real stock is not disclosed.
type ShopQuotedLine struct {
	domain.ShopRef
	Found        bool                    `json:"found"`
	Name         string                  `json:"name"`
	Unit         string                  `json:"unit"`
	Quantity     int                     `json:"quantity"`
	Available    int                     `json:"available"`
	Priced       bool                    `json:"priced"`
	UnitPriceNet int64                   `json:"unit_price_net"`
	TotalNet     int64                   `json:"total_net"`
	DayRateNet   int64                   `json:"day_rate_net"` // 0 when the total is no plain number of days
	Category     string                  `json:"category"`
	Consumable   bool                    `json:"consumable"`
	Included     []domain.ShopContent    `json:"included"`
	Allocations  []domain.ShopAllocation `json:"allocations,omitempty"`
	Missing      []domain.ShopContent    `json:"missing,omitempty"`
}

type ShopQuote struct {
	Days  int              `json:"days"`
	Lines []ShopQuotedLine `json:"lines"`
}

// PublicItems lists the offer without anything the public must not see.
func (s *ShopService) PublicItems(ctx context.Context, tenant uuid.UUID, filter domain.ShopFilter) ([]domain.ShopItem, int64, error) {
	visible := true
	filter.Visible = &visible
	rows, total, err := s.store.Items(ctx, tenant, filter)
	if err != nil {
		return nil, 0, err
	}
	items := make([]domain.ShopItem, len(rows))
	for i, row := range rows {
		items[i] = row.ShopItem
	}
	return items, total, nil
}

func (s *ShopService) Categories(ctx context.Context, tenant uuid.UUID) ([]domain.ShopCategory, error) {
	return s.store.Categories(ctx, tenant)
}

// Detail describes one item of the public offer.
func (s *ShopService) Detail(ctx context.Context, tenant uuid.UUID, ref domain.ShopRef) (*domain.ShopDetail, error) {
	needs, err := s.store.Needs(ctx, tenant, []domain.ShopRef{ref}, true)
	if err != nil {
		return nil, err
	}
	need, ok := needs[ref]
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	detail := &domain.ShopDetail{ShopItem: need.Item, Included: need.Included(), Suggestions: []domain.ShopSuggestion{}}
	if ref.Kind != domain.ShopSet {
		if detail.Suggestions, err = s.store.Suggestions(ctx, tenant, ref); err != nil {
			return nil, err
		}
	}
	return detail, nil
}

// Quote calculates prices and what is free. Nothing is reserved.
func (s *ShopService) Quote(ctx context.Context, req ShopQuoteRequest) (*ShopQuote, error) {
	if req.TenantID == uuid.Nil || len(req.Lines) < 1 || len(req.Lines) > maxShopLines {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte 1 bis 50 Positionen angeben.")
	}
	from, until, err := AvailabilityBounds(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}
	refs := make([]domain.ShopRef, len(req.Lines))
	for i, line := range req.Lines {
		if !line.Valid() || line.Quantity < 1 || line.Quantity > domain.ShopMaxQuantity {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte je Position ein Gerät oder Set und eine Menge von 1 bis 1.000 angeben.")
		}
		refs[i] = line.ShopRef
	}
	needs, err := s.store.Needs(ctx, req.TenantID, refs, !req.Accepted)
	if err != nil {
		return nil, err
	}
	wanted, quantities := make([]domain.ShopNeed, len(req.Lines)), make([]int, len(req.Lines))
	prices := PriceBatchRequest{}
	for i, line := range req.Lines {
		wanted[i], quantities[i] = needs[line.ShopRef], line.Quantity
		prices.Lines = append(prices.Lines, shopPriceLine(line.ShopRef, line.Quantity, req.StartDate, req.EndDate))
	}
	stock, err := s.store.Free(ctx, req.TenantID, domain.ShopStockDemand(wanted, quantities), from, until)
	if err != nil {
		return nil, err
	}
	priced, err := s.pricing.CalculateBatch(ctx, req.TenantID, "", prices)
	if err != nil {
		return nil, err
	}
	mode, err := s.pricing.rules.BillingDay(ctx, req.TenantID)
	if err != nil {
		return nil, err
	}
	query, err := priceQuery(req.StartDate, req.EndDate, 1, mode)
	if err != nil {
		return nil, err
	}

	result := &ShopQuote{Days: query.Days, Lines: make([]ShopQuotedLine, len(req.Lines))}
	free, reserve := cloneStock(stock), cloneStock(stock)
	for i, line := range req.Lines {
		answer := ShopQuotedLine{ShopRef: line.ShopRef, Quantity: line.Quantity, Included: []domain.ShopContent{}}
		if need, ok := needs[line.ShopRef]; ok {
			if req.Separate {
				free = cloneStock(stock)
			}
			answer.Found, answer.Name, answer.Unit, answer.Included = true, need.Item.Name, need.Unit, need.Included()
			answer.Available = need.Take(free, line.Quantity)
			price := priced.Lines[i]
			answer.Category, answer.Consumable = price.Category, price.Consumable
			if price.Priced && price.Price.UnitPrice > 0 {
				answer.Priced, answer.UnitPriceNet, answer.TotalNet, answer.DayRateNet = true, price.Price.UnitPrice, price.Price.TotalNet, price.DayRate()
			}
			if req.Accepted {
				answer.Allocations, answer.Missing = need.Allocate(reserve, line.Quantity)
			}
		}
		result.Lines[i] = answer
	}
	return result, nil
}

func shopPriceLine(ref domain.ShopRef, quantity int, start, end string) PriceLineRequest {
	line := PriceLineRequest{Quantity: quantity, StartDate: start, EndDate: end}
	switch id := ref.ID; ref.Kind {
	case domain.ShopDevice:
		line.EquipmentID = &id
	case domain.ShopType:
		line.EquipmentTypeID = &id
	default:
		line.BundleID = &id
	}
	return line
}

func cloneStock(stock map[uuid.UUID]int64) map[uuid.UUID]int64 {
	result := make(map[uuid.UUID]int64, len(stock))
	for id, quantity := range stock {
		result[id] = quantity
	}
	return result
}

// Overview lists everything that could be offered, with its price for one day.
func (s *ShopService) Overview(ctx context.Context, tenant uuid.UUID, filter domain.ShopFilter) ([]domain.ShopStaffItem, int64, error) {
	items, total, err := s.store.Items(ctx, tenant, filter)
	if err != nil || len(items) == 0 {
		return items, total, err
	}
	today := time.Now().Format(priceDate)
	prices := PriceBatchRequest{}
	for _, item := range items {
		prices.Lines = append(prices.Lines, shopPriceLine(item.ShopRef, 1, today, today))
	}
	priced, err := s.pricing.CalculateBatch(ctx, tenant, "", prices)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		if price := priced.Lines[i]; price.Priced && price.Price.UnitPrice > 0 {
			items[i].DayPriceNet = &price.Price.UnitPrice
		}
	}
	return items, total, nil
}

// Change switches items on or off or saves the text of one.
func (s *ShopService) Change(ctx context.Context, tenant, actor uuid.UUID, change domain.ShopChange) error {
	if err := change.Validate(); err != nil {
		return err
	}
	return s.store.Change(ctx, tenant, actor, change)
}
