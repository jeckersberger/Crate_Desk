package postgres

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"net/http"
)

func (s *shopTest) tick() {
	s.Helper()
	for _, run := range []func(context.Context) error{s.worker.Notify, s.worker.Mail, s.worker.Expire} {
		if err := run(context.Background()); err != nil {
			s.Fatal(err)
		}
	}
}

func (s *shopTest) exec(sql string, args ...any) {
	s.Helper()
	if _, err := s.repo.pool.Exec(context.Background(), sql, args...); err != nil {
		s.Fatal(err)
	}
}

func TestShopTellsStaffAndCustomerOnce(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	receipt := s.place(s.order(2, 2380))
	s.tick()
	s.tick()
	if len(s.near.notices) != 1 || len(s.near.mails) != 1 {
		t.Fatalf("%d Hinweise, %d Mails", len(s.near.notices), len(s.near.mails))
	}
	notice, mail := s.near.notices[0], s.near.mails[0]
	if notice.Type != "shop_order" || !strings.Contains(notice.Title, "WS-1001") || strings.Contains(notice.Title+notice.Text, "Erika") {
		t.Fatalf("%+v", notice)
	}
	body := mail["html_body"].(string)
	if mail["to"] != "erika@example.test" || strings.Contains(body, "früh") || strings.Contains(body, "Erika") || !strings.Contains(body, "https://app.example.test/shop/bestellung#"+receipt.Data.Token) ||
		!strings.Contains(body, "23,80 €") || !strings.Contains(body, "erst zustande") {
		t.Fatalf("%v", mail)
	}
	s.want(first(s.staff("manager", s.near.tenant, "POST", "/orders/"+s.placed(receipt.Data.Token).String()+"/reject", map[string]any{"message": "Leider <ausgebucht>"})), "", 200)
	s.near.mailing = "failure"
	s.tick()
	s.near.mailing = "accepted"
	s.tick()
	if len(s.near.mails) != 2 {
		t.Fatalf("Wiederholung ohne Abstand: %d", len(s.near.mails))
	}
	s.exec(`UPDATE shop_mails SET next_at=NOW()`)
	s.tick()
	s.tick()
	if len(s.near.mails) != 3 || !strings.Contains(s.near.mails[2]["html_body"].(string), "Leider &lt;ausgebucht&gt;") {
		t.Fatalf("%d Mails: %v", len(s.near.mails), s.near.mails[len(s.near.mails)-1])
	}
}

func TestShopForgetsOldOrders(t *testing.T) {
	s, ctx := newShopTest(t, nil), context.Background()
	s.settings(nil)
	old, fresh := s.place(s.order(1, 1190)), s.place(s.order(1, 1190))
	open := s.place(s.order(1, 1190))
	oldID := s.placed(old.Data.Token)
	for _, receipt := range []sent{old, fresh} {
		s.withToken("POST", "/order/cancel", receipt.Data.Token)
	}
	s.exec(`UPDATE shop_orders SET closed_at=NOW()-INTERVAL '181 days' WHERE id=$1`, oldID)
	s.exec(`UPDATE shop_orders SET created_at=NOW()-INTERVAL '900 days' WHERE id=$1`, s.placed(open.Data.Token))
	s.tick()
	order, err := s.repo.Get(ctx, s.near.tenant, oldID)
	if err != nil || order.Email+order.Phone+order.Street+order.City+order.Remark+order.Token != "" || order.Name != "Anonymisiert" || order.AnonymizedAt == nil || order.TotalNet != 1000 {
		t.Fatalf("%+v %v", order, err)
	}
	if code, _ := s.withToken("GET", "/order", old.Data.Token); code != 404 {
		t.Fatalf("Statuslink nach Ablauf: %d", code)
	}
	for _, receipt := range []sent{fresh, open} {
		if order, err := s.repo.ByToken(ctx, s.near.tenant, receipt.Data.Token); err != nil || order.Name != "Erika Muster" {
			t.Fatalf("zu früh entfernt: %+v %v", order, err)
		}
	}
}

func TestPersonalDataIncludesShopOrders(t *testing.T) {
	s := newShopTest(t, nil)
	s.settings(nil)
	customer, foreign := uuid.New(), uuid.New()
	s.exec(`INSERT INTO customers (id, tenant_id, company_name, email) VALUES ($1,$2,'Erika Muster','erika@example.test'), ($3,$4,'Erika Muster','erika@example.test')`, customer, s.near.tenant, foreign, uuid.New())
	receipt := s.place(s.order(1, 1190))
	admin := func(path string, body any) (int, string) {
		return s.request("POST", "/api/v1/customers/"+customer.String()+path, "198.51.100.9", body, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), s.near.tenant, "a@test.example", "admin"))
		})
	}
	code, answer := admin("/disclosure", nil)
	if s.want(code, answer, 200); !strings.Contains(answer, "WS-1001") || !strings.Contains(answer, "Bitte früh") || strings.Contains(answer, receipt.Data.Token) {
		t.Fatal(answer)
	}
	code, answer = admin("/anonymization/preview", nil)
	if s.want(code, answer, 200); !strings.Contains(answer, "Bestellung WS-1001 im Webshop") {
		t.Fatal(answer)
	}
	confirm := map[string]string{"confirm": "Erika Muster"}
	if code, _ := admin("/anonymization", confirm); code != 409 {
		t.Fatalf("offene Bestellung übergangen: %d", code)
	}
	id := s.placed(receipt.Data.Token)
	s.withToken("POST", "/order/cancel", receipt.Data.Token)
	if code, answer := admin("/anonymization", confirm); code != 204 {
		t.Fatalf("%d %s", code, answer)
	}
	order, err := s.repo.Get(context.Background(), s.near.tenant, id)
	if err != nil || order.Email != "" || order.Name != "Anonymisiert" {
		t.Fatalf("%+v %v", order, err)
	}
}
