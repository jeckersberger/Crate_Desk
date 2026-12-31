package postgres

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

func (s *shopTest) accept(id uuid.UUID, body map[string]any) (int, string) {
	return s.staff("manager", s.near.tenant, "POST", "/orders/"+id.String()+"/accept", body)
}

func (s *shopTest) customers() int {
	s.Helper()
	var count int
	if err := s.repo.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM customers`).Scan(&count); err != nil {
		s.Fatal(err)
	}
	return count
}

func TestAcceptingTwiceAtOnceMakesOneProject(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(func(o *domain.ShopSettings) { o.Delivery = true })
	order := s.order(3, 3570)
	order["company"], order["fulfilment"], order["delivery_street"], order["delivery_zip"], order["delivery_city"] = "Muster GmbH", "delivery", "Halle 3", "11111", "Messe"
	receipt := s.place(order)
	id := s.placed(receipt.Data.Token)
	if code, _ := s.accept(id, map[string]any{"action": "confirm"}); code != 400 {
		t.Fatalf("ohne Kunde: %d", code)
	}
	var group sync.WaitGroup
	for range 5 {
		group.Go(func() {
			// The loser of a race may be told to reload, but nothing is doubled.
			if code, answer := s.accept(id, map[string]any{"action": "confirm", "new_customer": true, "message": "Bis dann"}); code != 200 && code != 409 {
				t.Errorf("%d %s", code, answer)
			}
		})
	}
	group.Wait()
	code, answer := s.accept(id, map[string]any{"action": "confirm"})
	if s.want(code, answer, 200); !strings.Contains(answer, `"status":"confirmed"`) || s.near.created != 2 || s.customers() != 1 {
		t.Fatalf("%d angelegt, %d Kunden: %s", s.near.created, s.customers(), answer)
	}
	raw, _ := json.Marshal(s.near.project)
	for _, want := range []string{`"article":{"id":"`, `"kind":"type"`, `"quantity":3`, "Movinghead, Miete 04.05.2026 bis 05.05.2026", `"contents":"1 × Kabel"`, `"section":"rental"`, `"category":"Lichttechnik"`, `"duration":2`, `"duration_unit":"Tage"`, `"duration_rate":`, `"venue_address":"Halle 3, 11111 Messe"`, `"contact_name":"Erika Muster"`, "Webshop WS-1001 – Muster GmbH"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("Projekt ohne %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), `"equipment_id":"`) {
		t.Errorf("Gerätetyp als einzelnes Gerät: %s", raw)
	}
	var first, last string
	if err := s.repo.pool.QueryRow(context.Background(), `SELECT first_name, last_name FROM contacts`).Scan(&first, &last); err != nil || first != "Erika" || last != "Muster" {
		t.Fatalf("Ansprechpartner %q %q %v", first, last, err)
	}
	code, answer = s.withToken("GET", "/order", receipt.Data.Token)
	if s.want(code, answer, 200); !strings.Contains(answer, `"status":"confirmed"`) || !strings.Contains(answer, "Bis dann") || strings.Contains(answer, `"can_withdraw":true`) {
		t.Fatal(answer)
	}
	if code, _ := s.withToken("POST", "/order/cancel", receipt.Data.Token); code != 409 {
		t.Fatalf("bestätigte Bestellung zurückgezogen: %d", code)
	}
}

func TestAcceptanceContinuesAfterAFailure(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	id := s.placed(s.place(s.order(1, 1190)).Data.Token)
	for _, down := range []string{"/quotes", "/status", "/from-quote", "/project"} {
		s.near.down = down
		if code, answer := s.accept(id, map[string]any{"action": "confirm", "new_customer": true}); code != 503 || !strings.Contains(answer, "erreichbar") {
			t.Fatalf("%s: %d %s", down, code, answer)
		}
	}
	s.near.down = ""
	// Half accepted, the customer can no longer withdraw and staff not reject blindly.
	code, answer := s.accept(id, map[string]any{"action": "confirm", "new_customer": true})
	if s.want(code, answer, 200); s.near.created != 2 || s.customers() != 1 {
		t.Fatalf("%d angelegt, %d Kunden", s.near.created, s.customers())
	}
	if code, _ := s.staff("manager", s.near.tenant, "POST", "/orders/"+id.String()+"/reject", map[string]any{}); code != 409 {
		t.Fatalf("bestätigte Bestellung abgelehnt: %d", code)
	}
}

func TestAcceptNamesShortagesAndKeepsCustomers(t *testing.T) {
	s, ctx := newShopTest(t, nil), context.Background()
	s.settings(nil)
	if _, err := s.repo.pool.Exec(ctx, `INSERT INTO customers (id, tenant_id, company_name, email, phone) VALUES ($1,$2,'Stammkunde','ERIKA@example.test','alt'), ($3,$4,'Fremd','erika@example.test','')`,
		uuid.New(), s.near.tenant, uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	id := s.placed(s.place(s.order(4, 4760)).Data.Token)
	code, answer := s.staff("manager", s.near.tenant, "GET", "/orders/"+id.String(), nil)
	var detail struct {
		Data struct {
			Matches []struct{ ID, CompanyName string }
			Stock   []struct{ Available int }
		}
	}
	if err := json.Unmarshal([]byte(strings.ReplaceAll(s.want(code, answer, 200), "company_name", "CompanyName")), &detail); err != nil || len(detail.Data.Matches) != 1 || detail.Data.Matches[0].CompanyName != "Stammkunde" || detail.Data.Stock[0].Available != 4 {
		t.Fatalf("%v %s", err, answer)
	}
	s.near.articles[s.device] = article{"Movinghead", 1000, 3}
	body := map[string]any{"action": "confirm", "customer_id": detail.Data.Matches[0].ID}
	if code, answer := s.accept(id, body); code != 409 || !strings.Contains(answer, `"name":"Movinghead","missing":1`) || s.near.created != 0 {
		t.Fatalf("%d %s", code, answer)
	}
	body["allow_shortage"] = true
	code, answer = s.accept(id, body)
	s.want(code, answer, 200)
	var phone string
	if err := s.repo.pool.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, detail.Data.Matches[0].ID).Scan(&phone); err != nil || phone != "alt" || s.customers() != 2 {
		t.Fatalf("Stammdaten verändert: %q %v", phone, err)
	}

	// Another company sees and changes nothing.
	for _, call := range [][2]string{{"GET", ""}, {"POST", "/accept"}, {"POST", "/reject"}, {"PUT", "/note"}} {
		if code, answer := s.staff("admin", uuid.New(), call[0], "/orders/"+id.String()+call[1], map[string]any{"action": "quote", "new_customer": true}); code != 404 {
			t.Errorf("%v fremde Firma: %d %s", call, code, answer)
		}
	}
	for _, role := range []string{"user", "viewer"} {
		if code, _ := s.staff(role, s.near.tenant, "GET", "/orders/"+id.String(), nil); code != 403 {
			t.Errorf("%s liest die Bestellung: %d", role, code)
		}
	}
}

func TestQuoteFirstThenConfirm(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	kind, open, _ := strings.Cut(s.open, "/")
	order := s.order(1, 1190)
	order["lines"] = append(order["lines"].([]any), map[string]any{"kind": kind, "id": open, "quantity": 1})
	receipt := s.place(order)
	id := s.placed(receipt.Data.Token)
	if code, answer := s.accept(id, map[string]any{"action": "confirm", "new_customer": true}); code != 409 || !strings.Contains(answer, "Preis") {
		t.Fatalf("ohne Preis bestätigt: %d %s", code, answer)
	}
	for range 2 {
		code, answer := s.accept(id, map[string]any{"action": "quote", "new_customer": true})
		if s.want(code, answer, 200); !strings.Contains(answer, `"status":"quoted"`) || s.near.created != 1 || s.customers() != 1 {
			t.Fatalf("%d: %s", s.near.created, answer)
		}
	}
	if code, answer := s.accept(id, map[string]any{"action": "confirm"}); code != 409 || !strings.Contains(answer, "AN-1") {
		t.Fatalf("Angebot ohne Preis bestätigt: %d %s", code, answer)
	}
	// Staff has written the price into the quote and the customer has accepted it.
	stored, _ := s.repo.Get(context.Background(), s.near.tenant, id)
	quote := stored.QuoteID.String()
	s.near.items[quote].([]any)[1].(map[string]any)["unit_price"] = 5000
	s.near.quotes[quote]["status"] = "accepted"
	code, answer := s.accept(id, map[string]any{"action": "confirm"})
	if s.want(code, answer, 200); s.near.created != 2 || !strings.Contains(answer, `"status":"confirmed"`) {
		t.Fatal(answer)
	}

	// A deleted draft is written again; a declined quote is not overruled.
	second := s.placed(s.place(s.order(1, 1190)).Data.Token)
	s.want(first(s.accept(second, map[string]any{"action": "quote", "new_customer": true})), "", 200)
	stored, _ = s.repo.Get(context.Background(), s.near.tenant, second)
	delete(s.near.quotes, stored.QuoteID.String())
	delete(s.near.quotes, second.String())
	s.want(first(s.accept(second, map[string]any{"action": "quote"})), "", 200)
	stored, _ = s.repo.Get(context.Background(), s.near.tenant, second)
	s.near.quotes[stored.QuoteID.String()]["status"] = "declined"
	if code, answer := s.accept(second, map[string]any{"action": "confirm"}); code != 409 || !strings.Contains(answer, "abgelehnt") {
		t.Fatalf("%d %s", code, answer)
	}
}

func first(code int, _ string) int { return code }

func TestConsumablesHaveNoRentalPeriodInTheQuote(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	order := s.order(1, 3534)
	kind, id, _ := strings.Cut(tapeArticle, "/")
	order["lines"] = []any{map[string]any{"kind": kind, "id": id, "quantity": 3}}
	receipt := s.place(order)
	code, answer := s.accept(s.placed(receipt.Data.Token), map[string]any{"action": "quote", "new_customer": true})
	s.want(code, answer, 200)
	raw, _ := json.Marshal(s.near.quote["items"])
	for _, want := range []string{`"description":"Tape"`, `"section":"consumable"`, `"unit_price":990`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("Angebot ohne %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "duration") {
		t.Errorf("Verbrauchsmaterial mit Mietdauer: %s", raw)
	}
}

func TestOrderInEnglishGetsEnglishTexts(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	order := s.order(2, 2380)
	code, answer := s.request("POST", "/api/v1/public/shop/orders", newAddress(), order, func(r *http.Request) { r.Header.Set("Accept-Language", "en") })
	var receipt sent
	if err := json.Unmarshal([]byte(s.want(code, answer, 201)), &receipt); err != nil {
		t.Fatal(err)
	}
	s.tick()
	mail := s.near.mails[0]
	body := mail["html_body"].(string)
	for _, want := range []string{"Hello,", "Rental period: 4 May 2026 – 5 May 2026", "Total: 23.80 EUR incl. 19% VAT", "once we confirm it"} {
		if !strings.Contains(body, want) {
			t.Errorf("E-Mail ohne %q: %s", want, body)
		}
	}
	if mail["subject"] != "We have received your request WS-1001" {
		t.Errorf("Betreff %v", mail["subject"])
	}
	code, answer = s.accept(s.placed(receipt.Data.Token), map[string]any{"action": "quote", "new_customer": true})
	s.want(code, answer, 200)
	var language string
	if err := s.repo.pool.QueryRow(context.Background(), `SELECT document_language FROM customers`).Scan(&language); err != nil || language != "en" {
		t.Fatalf("Kunde: %q %v", language, err)
	}
	raw, _ := json.Marshal(s.near.quote)
	for _, want := range []string{`"language":"en"`, "Your request WS-1001 in our web shop", "Movinghead, rental 4 May 2026 to 5 May 2026", `"contents":"1 × Kabel"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("Angebot ohne %s: %s", want, raw)
		}
	}
}
