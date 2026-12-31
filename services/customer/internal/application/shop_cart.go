package application

import (
	"context"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// mergeLines checks the cart and adds up lines for the same item.
func mergeLines(lines []domain.ShopLine) ([]domain.ShopLine, error) {
	if len(lines) == 0 || len(lines) > domain.MaxShopLines {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte 1 bis 50 verschiedene Artikel in den Warenkorb legen.")
	}
	merged, index := []domain.ShopLine{}, map[domain.ShopRef]int{}
	for _, line := range lines {
		if !line.Valid() || line.Quantity < 1 || line.Quantity > domain.MaxShopQuantity {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte je Artikel eine Menge von 1 bis 1.000 angeben.")
		}
		if at, known := index[line.ShopRef]; known {
			if merged[at].Quantity += line.Quantity; merged[at].Quantity > domain.MaxShopQuantity {
				return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte je Artikel eine Menge von 1 bis 1.000 angeben.")
			}
			continue
		}
		index[line.ShopRef] = len(merged)
		merged = append(merged, line)
	}
	return merged, nil
}

// Quote prices the cart and tells what is free. Nothing is reserved. With a
// place it also prices the delivery there.
func (s *ShopService) Quote(ctx context.Context, start, end string, lines []domain.ShopLine, to *domain.ShopDestination) (*ShopCart, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	cart, _, err := s.cart(ctx, shop, start, end, lines, to)
	return cart, err
}

func (s *ShopService) cart(ctx context.Context, shop *shopFront, start, end string, lines []domain.ShopLine, to *domain.ShopDestination) (*ShopCart, *domain.ShopOrder, error) {
	period, err := s.checkPeriod(shop.settings, start, end)
	if err != nil {
		return nil, nil, err
	}
	if lines, err = mergeLines(lines); err != nil {
		return nil, nil, err
	}
	quote, err := s.catalog.Quote(ctx, shop.company.TenantID, domain.ShopQuoteQuery{Start: start, End: end, Lines: lines})
	if err != nil {
		return nil, nil, err
	}
	order := &domain.ShopOrder{TenantID: shop.company.TenantID, Mode: shop.settings.Mode, StartsAt: period.from, EndsAt: period.until, Days: quote.Days,
		PricesShown: shop.settings.ShowPrices, Kleinunternehmer: shop.company.Kleinunternehmer, VatRate: shop.company.VatRate()}
	cart := &ShopCart{Days: quote.Days, Complete: true, Available: true, Lines: make([]ShopCartLine, len(lines))}
	for i, line := range quote.Lines {
		cart.Lines[i] = ShopCartLine{ShopLine: lines[i], Found: line.Found, Name: line.Name, Unit: line.Unit, Available: line.Available, Included: append([]domain.ShopContent{}, line.Included...)}
		item := domain.ShopOrderItem{ShopLine: lines[i], ShopUsage: line.ShopUsage, Name: line.Name, Unit: line.Unit, Included: cart.Lines[i].Included}
		cart.Available = cart.Available && line.Found && line.Available >= lines[i].Quantity
		if line.Priced {
			price := line.UnitPriceNet
			item.UnitPriceNet = &price
		}
		order.Items = append(order.Items, item)
	}
	if to != nil && shop.settings.Delivery {
		s.priceDelivery(ctx, shop, order, *to)
	}
	order.TotalNet, order.TotalVat, order.TotalGross = shopTotals(order)
	cart.Delivery = shopDelivery(order)
	if !shop.settings.ShowPrices {
		cart.Complete = false
		return cart, order, nil
	}
	for i, price := range shopLinePrices(order) {
		cart.Lines[i].Price, cart.Complete = price, cart.Complete && price != nil
	}
	cart.Total = shopTotal(order)
	return cart, order, nil
}

// shopGoods is the value of everything with a price, without the delivery.
func shopGoods(order *domain.ShopOrder) (net int64) {
	for _, item := range order.Items {
		if item.UnitPriceNet != nil {
			net += *item.UnitPriceNet * int64(item.Quantity)
		}
	}
	return net
}

func shopTotals(order *domain.ShopOrder) (net, vat, gross int64) {
	net = shopGoods(order)
	if order.DeliveryNet != nil {
		net += *order.DeliveryNet
	}
	vat = domain.ShopVat(net, order.VatRate)
	return net, vat, net + vat
}

func shopTotal(order *domain.ShopOrder) *ShopTotal {
	if order.DeliveryNet != nil {
		return &ShopTotal{Net: order.TotalNet, Vat: order.TotalVat, Gross: order.TotalGross}
	}
	for _, item := range order.Items {
		if item.UnitPriceNet != nil {
			return &ShopTotal{Net: order.TotalNet, Vat: order.TotalVat, Gross: order.TotalGross}
		}
	}
	return nil // nothing has a price yet
}

// shopLinePrices rounds so that the lines, followed by the delivery, add up to
// the total exactly.
func shopLinePrices(order *domain.ShopOrder) []*ShopPrice {
	prices := make([]*ShopPrice, len(order.Items))
	var net, before int64
	for i, item := range order.Items {
		if item.UnitPriceNet == nil {
			continue
		}
		line := *item.UnitPriceNet * int64(item.Quantity)
		net += line
		gross := net + domain.ShopVat(net, order.VatRate)
		prices[i], before = &ShopPrice{Net: line, Gross: gross - before}, gross
	}
	return prices
}

func details(base *apperrors.AppError, value any) error {
	result := *base
	result.Details = value
	return &result
}
