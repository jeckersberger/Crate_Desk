package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type inbox struct {
	messages map[uuid.UUID]notify.Message
	calls    int
	down     bool
}

func (i *inbox) Send(_ context.Context, m notify.Message) error {
	i.calls++
	if i.down {
		return errors.New("Benachrichtigungsdienst nicht erreichbar")
	}
	i.messages[m.ID] = m
	return nil
}

func TestCustomerAnswerIsReportedReliably(t *testing.T) {
	ctx, pool := context.Background(), migrated(t)
	company := &inbox{messages: map[uuid.UUID]notify.Message{}, down: true}
	notices := application.NewNotices(NewNoticeRepo(pool), company)
	service, woken := application.NewQuoteService(NewStore(pool), nil, nil, "", zerolog.Nop()), 0
	service.OnAnswer(func() { woken++ })

	tenant := uuid.New()
	insert := func(number, status, valid string) (uuid.UUID, string) {
		id, token := uuid.New(), strings.Repeat("x", 42)+number[len(number)-1:]
		_, err := pool.Exec(ctx, `INSERT INTO quotes (id, tenant_id, quote_number, status, customer_name, quote_date, valid_until, public_token) VALUES ($1,$2,$3,$4,'Muster GmbH','2020-01-01',$5,$6)`, id, tenant, number, status, valid, token)
		must(t, err)
		return id, token
	}
	quote, token := insert("AN-1", "sent", "2999-01-01")
	_, late := insert("AN-2", "sent", "2020-02-01")
	_, err := service.RespondViaPortal(ctx, late, "accepted", "")
	mustFail(t, "abgelaufenes Angebot", err)
	must(t, notices.Answers(ctx))
	if woken != 0 || company.calls != 0 {
		t.Fatal("ohne gültige Antwort gibt es nichts zu melden")
	}

	// Der Kunde merkt nichts davon, dass der Benachrichtigungsdienst fehlt.
	view, err := service.RespondViaPortal(ctx, token, "accepted", "Bitte mit Aufbau")
	must(t, err)
	if view.Quote.Status != domain.QuoteStatusAccepted || woken != 1 {
		t.Fatalf("%+v, geweckt: %d", view.Quote, woken)
	}
	mustFail(t, "Hinweis ohne Dienst", notices.Answers(ctx))
	company.down = false
	must(t, notices.Answers(ctx))
	// Neustart und zweiter Lauf melden nichts noch einmal.
	must(t, application.NewNotices(NewNoticeRepo(pool), company).Answers(ctx))
	if company.calls != 2 || len(company.messages) != 1 {
		t.Fatalf("%d Aufrufe, %d Hinweise", company.calls, len(company.messages))
	}
	for _, m := range company.messages {
		if m.TenantID != tenant || m.UserID != nil || m.Type != "quote_answered" || *m.ReferenceID != quote || m.Title != "Angebot AN-1 angenommen" ||
			m.Text != "Muster GmbH hat das Angebot angenommen. Nachricht: Bitte mit Aufbau" {
			t.Fatalf("%+v", m)
		}
	}
	_, token = insert("AN-3", "sent", "2999-01-01")
	_, err = service.RespondViaPortal(ctx, token, "declined", "")
	must(t, err)
	must(t, notices.Answers(ctx))
	if len(company.messages) != 2 {
		t.Fatal("auch eine Ablehnung wird gemeldet")
	}
}

func TestOverdueInvoicesOncePerCompanyAndDay(t *testing.T) {
	ctx, pool := context.Background(), migrated(t)
	late, punctual := uuid.New(), uuid.New()
	insert := func(tenant uuid.UUID, number, kind, status, due string, paid int) {
		_, err := pool.Exec(ctx, `INSERT INTO invoices (id, tenant_id, invoice_number, invoice_type, status, customer_name, invoice_date, due_date, total_gross, amount_paid)
			VALUES ($1,$2,$3,$4,$5,'Kunde','2026-01-01',$6,100,$7)`, uuid.New(), tenant, number, kind, status, due, paid)
		must(t, err)
	}
	insert(late, "RE-1", "invoice", "sent", "2026-04-01", 0)
	insert(late, "RE-2", "invoice", "partial_paid", "2026-04-20", 40)
	insert(late, "RE-3", "invoice", "sent", "2026-05-01", 0)
	insert(late, "RE-4", "invoice", "draft", "2026-04-01", 0)
	insert(punctual, "RE-1", "invoice", "sent", "2026-05-01", 0)
	notices := application.NewNotices(NewNoticeRepo(pool), nil)
	first, err := notices.Overdue(ctx, "2026-05-01")
	must(t, err)
	if len(first) != 1 || first[0].TenantID != late || first[0].Title != "2 Rechnungen sind überfällig" || !strings.Contains(first[0].Text, "01.04.2026") || first[0].ReferenceType != "dunning" {
		t.Fatalf("%+v", first)
	}
	again, err := notices.Overdue(ctx, "2026-05-01")
	must(t, err)
	next, err := notices.Overdue(ctx, "2026-05-02")
	must(t, err)
	if again[0].ID != first[0].ID || len(next) != 2 || next[0].ID == first[0].ID || next[1].ID == first[0].ID {
		t.Fatal("eine Kennung je Firma und Tag erwartet")
	}
}

func TestDocumentRemembersLastMail(t *testing.T) {
	ctx, pool := context.Background(), migrated(t)
	repo, tenant, quote := NewStore(pool).Repos().Documents, uuid.New(), uuid.New()
	document := &domain.BusinessDocument{ID: uuid.New(), TenantID: tenant, Kind: domain.LayoutOrderConfirmation, Number: "AB-1", DocumentDate: "2026-05-01", CustomerName: "Kunde",
		QuoteID: &quote, RequestID: uuid.New(), CreatedBy: uuid.New(), PDF: []byte("%PDF")}
	must(t, repo.Create(ctx, document))
	for _, to := range []string{"", "alt@example.test", "neu@example.test"} {
		if to != "" {
			must(t, repo.AddMail(ctx, document, to, uuid.New()))
		}
		list, err := repo.List(ctx, tenant, domain.DocumentFilter{QuoteID: &quote})
		must(t, err)
		if len(list) != 1 || list[0].SentTo != to || (list[0].SentAt != nil) != (to != "") {
			t.Fatalf("%q: %+v", to, list)
		}
	}
}
