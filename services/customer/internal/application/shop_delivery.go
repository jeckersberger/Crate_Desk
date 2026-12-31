package application

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

const (
	// maxRoadsPerDay keeps visitors from using up the quota of the company at the route service.
	maxRoadsPerDay = 200
	maxRoadsKept   = 5000
	roadBudget     = 5 * time.Second
	noRoad         = -1
)

// shopRoads remembers distances: the same place is asked for again and again
// while somebody fills in the form.
type shopRoads struct {
	mu    sync.Mutex
	known map[string]int
	day   string
	asked int
}

// recall returns the distance, or whether the route service may be asked.
func (r *shopRoads) recall(key, today string) (km int, known, ask bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if km, known = r.known[key]; known {
		return km, true, false
	}
	if r.day != today {
		r.day, r.asked = today, 0
	}
	if r.asked >= maxRoadsPerDay {
		return 0, false, false
	}
	r.asked++
	return 0, false, true
}

func (r *shopRoads) keep(key string, km int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.known == nil || len(r.known) >= maxRoadsKept {
		r.known = map[string]int{}
	}
	r.known[key] = km
}

// distance is nil when it cannot be worked out; the delivery is then on request.
// Only postcode and town leave the server, never a street or a name.
func (s *ShopService) distance(ctx context.Context, company *domain.ShopCompany, to domain.ShopDestination) *int {
	from := company.Street + ", " + company.Zip + " " + company.City + ", Deutschland"
	target := to.Zip + " " + to.City + ", Deutschland"
	key := strings.ToLower(from + "|" + target)
	km, known, ask := s.roads.recall(key, s.now().Format(time.DateOnly))
	if ask {
		ctx, cancel := context.WithTimeout(ctx, roadBudget)
		defer cancel()
		road, err := s.catalog.Distance(ctx, company.TenantID, from, target)
		var app *apperrors.AppError
		switch {
		case err == nil:
			km, known = int(math.Ceil(road)), true
		case errors.As(err, &app) && app.HTTPStatus == http.StatusBadRequest:
			km, known = noRoad, true // there is no such place or no road to it
		default:
			s.logger.Warn().Err(err).Msg("distance for delivery not available")
		}
		if known {
			s.roads.keep(key, km)
		}
	}
	if !known || km == noRoad {
		return nil
	}
	return &km
}

// priceDelivery notes in the order what bringing it to the place costs.
func (s *ShopService) priceDelivery(ctx context.Context, shop *shopFront, order *domain.ShopOrder, to domain.ShopDestination) {
	order.Fulfilment = domain.ShopDelivery
	pricing := shop.settings.DeliveryPricing
	if !to.Complete() {
		return
	}
	if pricing.Mode == domain.DeliveryDistance {
		order.DeliveryKm = s.distance(ctx, shop.company, to)
	}
	order.DeliveryNet = pricing.Price(shopGoods(order), to.Zip, order.DeliveryKm)
}

// shopDelivery is what the customer learns about the delivery of an order.
func shopDelivery(order *domain.ShopOrder) *ShopDeliveryCost {
	if order.Fulfilment != domain.ShopDelivery {
		return nil
	}
	cost := &ShopDeliveryCost{}
	if order.PricesShown && order.DeliveryNet != nil {
		goods := shopGoods(order)
		cost.Km = order.DeliveryKm
		cost.Price = &ShopPrice{Net: *order.DeliveryNet, Gross: order.TotalGross - goods - domain.ShopVat(goods, order.VatRate)}
	}
	return cost
}

func shopDeliveryTerms(shop *shopFront) ShopDeliveryTerms {
	pricing, rate := shop.settings.DeliveryPricing, shop.company.VatRate()
	terms := ShopDeliveryTerms{Mode: pricing.Mode}
	if !shop.settings.Delivery || !shop.settings.ShowPrices || pricing.Mode == domain.DeliveryOnRequest {
		return ShopDeliveryTerms{Mode: domain.DeliveryOnRequest}
	}
	final := func(net int64) *int64 { gross := net + domain.ShopVat(net, rate); return &gross }
	if pricing.Mode == domain.DeliveryFlat {
		terms.Flat = final(pricing.FlatNet)
	}
	if pricing.FreeFromNet > 0 {
		terms.FreeFrom = final(pricing.FreeFromNet)
	}
	return terms
}

// shopTransport is the section of a quote for everything on wheels.
const shopTransport = "transport"

// shopDeliveryNote tells staff on the quote where the price of the delivery stands.
func shopDeliveryNote(o *domain.ShopOrder) string {
	switch {
	case o.DeliveryNet == nil:
		return " – Lieferkosten sind noch nicht enthalten"
	case *o.DeliveryNet == 0:
		return " – die Lieferung ist kostenlos"
	case o.DeliveryKm != nil:
		return " – Lieferkosten für " + strconv.Itoa(*o.DeliveryKm) + " km einfache Strecke sind enthalten"
	}
	return " – Lieferkosten sind enthalten"
}
