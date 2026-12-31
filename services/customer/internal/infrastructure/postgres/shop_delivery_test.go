package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// delivered is the order for a place; with a price that the customer has seen.
func (s *shopTest) delivered(quantity int, gross int64, zip, city string) map[string]any {
	order := s.order(quantity, gross)
	order["fulfilment"], order["delivery_street"], order["delivery_zip"], order["delivery_city"] = "delivery", "Geheimstr. 7", zip, city
	return order
}

type deliveryQuote struct {
	Data struct {
		Total    *struct{ Net, Vat, Gross int64 }
		Delivery *struct {
			Price *struct{ Net, Gross int64 }
			Km    *int
		}
	}
}

func (s *shopTest) deliveryTo(quantity int, place any) deliveryQuote {
	s.Helper()
	order := s.order(quantity, 0)
	code, answer := s.visitor("POST", "/quote", map[string]any{"start": order["start"], "end": order["end"], "lines": order["lines"], "delivery": place})
	var quote deliveryQuote
	if err := json.Unmarshal([]byte(s.want(code, answer, 200)), &quote); err != nil {
		s.Fatal(err)
	}
	return quote
}

func (s *shopTest) document(id uuid.UUID, body map[string]any) (quote, answer string) {
	s.Helper()
	code, answer := s.accept(id, body)
	s.want(code, answer, 200)
	raw, _ := json.Marshal(s.near.quote)
	return string(raw), answer
}

func TestShopPricesDeliveryByDistance(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(func(o *domain.ShopSettings) {
		o.Delivery = true
		o.DeliveryPricing = domain.ShopDeliveryPricing{Mode: domain.DeliveryDistance, BaseNet: 2000, PerKmNet: 90, MaxKm: 50, FreeFromNet: 5000}
	})
	code, answer := s.visitor("GET", "/", nil)
	if s.want(code, answer, 200); !strings.Contains(answer, `"delivery_cost":{"mode":"distance","flat":null,"free_from":5950}`) || strings.Contains(answer, "per_km") {
		t.Fatal(answer)
	}
	if quote := s.deliveryTo(1, nil); quote.Data.Delivery != nil || quote.Data.Total.Gross != 1190 || len(s.near.roads) != 0 {
		t.Fatalf("Abholung: %+v", quote.Data)
	}
	place := map[string]any{"zip": "54321", "city": "Stadt", "country": "DE"}
	quote := s.deliveryTo(1, place)
	// 42 km: 20 Euro and 42 times 90 cents, net.
	if d := quote.Data.Delivery; d == nil || d.Price == nil || d.Price.Net != 5780 || d.Price.Gross != 6878 || *d.Km != 42 || quote.Data.Total.Gross != 8068 {
		t.Fatalf("Lieferung: %+v", quote.Data)
	}
	s.deliveryTo(2, map[string]any{"zip": " 54321", "city": "stadt "})
	if len(s.near.roads) != 1 || s.near.roads[0]["from"] != "Weg 1, 12345 Ort, Deutschland" || s.near.roads[0]["to"] != "54321 Stadt, Deutschland" {
		t.Fatalf("gefragt: %v", s.near.roads)
	}
	if quote := s.deliveryTo(5, place); quote.Data.Delivery.Price.Gross != 0 || quote.Data.Total.Gross != 5950 {
		t.Fatalf("ab Warenwert: %+v", quote.Data)
	}
	for _, other := range []map[string]any{{"zip": "99999", "city": "Nirgendwo"}, {"zip": "1010", "city": "Wien", "country": "AT"}, {"zip": "543"}, {}} {
		if quote := s.deliveryTo(1, other); quote.Data.Delivery == nil || quote.Data.Delivery.Price != nil || quote.Data.Total.Gross != 1190 {
			t.Fatalf("%v: %+v", other, quote.Data)
		}
	}
	s.deliveryTo(1, map[string]any{"zip": "99999", "city": "Nirgendwo"})
	if len(s.near.roads) != 2 {
		t.Fatalf("ein unbekannter Ort wird wieder gefragt: %v", s.near.roads)
	}

	if code, answer := s.visitor("POST", "/orders", s.delivered(1, 1190, "54321", "Stadt")); code != 409 || !strings.Contains(answer, "SHOP_PRICE_CHANGED") || !strings.Contains(answer, `"gross":8068`) {
		t.Fatalf("Lieferkosten verschwiegen: %d %s", code, answer)
	}
	receipt := s.place(s.delivered(1, 8068, "54321", "Stadt"))
	code, answer = s.withToken("GET", "/order", receipt.Data.Token)
	if s.want(code, answer, 200); !strings.Contains(answer, `"delivery":{"price":{"net":5780,"gross":6878},"km":42}`) || !strings.Contains(answer, `"gross":8068`) {
		t.Fatal(answer)
	}
	if err := s.worker.Mail(context.Background()); err != nil || !strings.Contains(s.near.mails[0]["html_body"].(string), "80,68 € inkl. 19 % MwSt., Lieferung enthalten") {
		t.Fatalf("%v %v", err, s.near.mails)
	}
	document, answer := s.document(s.placed(receipt.Data.Token), map[string]any{"action": "confirm", "new_customer": true})
	for _, want := range []string{`"description":"Lieferung nach 54321 Stadt"`, `"section":"transport"`, `"unit":"pauschal"`, `"unit_price":5780`, "42 km einfache Strecke sind enthalten"} {
		if !strings.Contains(document, want) {
			t.Errorf("Angebot ohne %s: %s", want, document)
		}
	}
	if !strings.Contains(answer, `"status":"confirmed"`) || !strings.Contains(answer, `"delivery_net":5780,"delivery_km":42`) {
		t.Fatal(answer)
	}
	project, _ := json.Marshal(s.near.project)
	if strings.Contains(string(project), "Lieferung nach") || !strings.Contains(string(project), "Movinghead") || !strings.Contains(string(project), "Geheimstr. 7, 54321 Stadt") {
		t.Fatalf("Projekt: %s", project)
	}
}

func TestShopDeliveryWithoutAPrice(t *testing.T) {
	s := newShopTest(t, nil)
	pricing := domain.ShopDeliveryPricing{Mode: domain.DeliveryDistance, BaseNet: 2000, MaxKm: 50}
	s.settings(func(o *domain.ShopSettings) { o.Delivery, o.DeliveryPricing = true, pricing })
	place := map[string]any{"zip": "54321", "city": "Stadt"}
	s.near.down = "/distance"
	if quote := s.deliveryTo(1, place); quote.Data.Delivery.Price != nil || quote.Data.Total.Gross != 1190 {
		t.Fatalf("%+v", quote.Data)
	}
	document, _ := s.document(s.placed(s.place(s.delivered(1, 1190, "54321", "Stadt")).Data.Token), map[string]any{"action": "quote", "new_customer": true})
	if !strings.Contains(document, "Lieferkosten sind noch nicht enthalten") || strings.Contains(document, "transport") {
		t.Fatal(document)
	}
	s.near.down = ""
	if quote := s.deliveryTo(1, place); quote.Data.Delivery.Price == nil {
		t.Fatal("ein Ausfall darf nicht hängen bleiben")
	}

	// Without visible prices nobody learns the one for the delivery, but the company does.
	s.settings(func(o *domain.ShopSettings) { o.Delivery, o.ShowPrices, o.DeliveryPricing = true, false, pricing })
	quote := s.deliveryTo(1, place)
	if quote.Data.Delivery == nil || quote.Data.Delivery.Price != nil || quote.Data.Delivery.Km != nil || quote.Data.Total != nil {
		t.Fatalf("%+v", quote.Data)
	}
	id := s.placed(s.place(s.delivered(1, 0, "54321", "Stadt")).Data.Token)
	code, answer := s.staff("manager", s.near.tenant, "GET", "/orders/"+id.String(), nil)
	if s.want(code, answer, 200); !strings.Contains(answer, `"total_net":3000`) || !strings.Contains(answer, `"delivery_net":2000`) {
		t.Fatal(answer)
	}

	// Switching the way of pricing keeps what was entered for the others.
	s.settings(func(o *domain.ShopSettings) {
		o.Delivery = true
		o.DeliveryPricing = domain.ShopDeliveryPricing{Mode: domain.DeliveryZones, MaxKm: 50, Zones: []domain.ShopZone{{Prefixes: []string{"54"}, Net: 1000}}}
	})
	if quote := s.deliveryTo(1, place); quote.Data.Delivery.Price.Gross != 1190 || quote.Data.Delivery.Km != nil {
		t.Fatalf("%+v", quote.Data)
	}
	code, answer = s.staff("admin", s.near.tenant, "GET", "/settings", nil)
	if s.want(code, answer, 200); !strings.Contains(answer, `"zones":[{"prefixes":["54"],"net":1000}]`) || !strings.Contains(answer, `"max_km":50`) {
		t.Fatal(answer)
	}
}

func TestShopAsksForDistancesOnlySoOften(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(func(o *domain.ShopSettings) {
		o.Delivery = true
		o.DeliveryPricing = domain.ShopDeliveryPricing{Mode: domain.DeliveryDistance, BaseNet: 2000, MaxKm: 50}
	})
	for i := range 210 {
		s.deliveryTo(1, map[string]any{"zip": "54321", "city": "Ort " + strings.Repeat("x", i%100) + string(rune('a'+i/100))})
	}
	if len(s.near.roads) != 200 {
		t.Fatalf("%d Anfragen", len(s.near.roads))
	}
	s.now = s.now.AddDate(0, 0, 1)
	if quote := s.deliveryTo(1, map[string]any{"zip": "54321", "city": "Morgen"}); quote.Data.Delivery.Price == nil {
		t.Fatal("am nächsten Tag geht es weiter")
	}
}
