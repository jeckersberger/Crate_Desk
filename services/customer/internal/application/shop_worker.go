package application

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ShopWorker does everything around an order that nobody has to wait for:
// notices to staff, mails to the customer and removing old personal data.
type ShopWorker struct {
	repo    domain.ShopRepository
	company func(context.Context) (*domain.ShopCompany, error)
	notices notify.Sender
	mailer  domain.ShopMailer
	// publicURL leads to the status page; without it mails carry no link.
	publicURL string
	logger    zerolog.Logger
}

// NewShopWorker: notices and mailer are nil when the services share no credential.
func NewShopWorker(repo domain.ShopRepository, catalog domain.ShopCatalog, notices notify.Sender, mailer domain.ShopMailer, publicURL string, logger zerolog.Logger) *ShopWorker {
	w := &ShopWorker{repo: repo, notices: notices, mailer: mailer, publicURL: strings.TrimRight(publicURL, "/"), logger: logger.With().Str("worker", "shop").Logger()}
	if catalog != nil {
		w.company = catalog.Company
	}
	return w
}

// Notify sends what has happened to staff. The text names no person.
func (w *ShopWorker) Notify(ctx context.Context) error {
	if w.notices == nil {
		return nil
	}
	open, err := w.repo.OpenNotices(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, n := range open {
		message := notify.Message{ID: notify.ID("shop_order", n.OrderID.String(), n.Kind), TenantID: n.TenantID, Type: "shop_order",
			ReferenceID: &n.OrderID, ReferenceType: "shop_order", Title: "Neue Bestellung im Webshop: " + n.Number,
			Text: fmt.Sprintf("%s, Mietzeitraum %s", positions(n.Positions), rental.FormatPeriod(n.StartsAt, n.EndsAt))}
		if n.Kind == "withdrawn" {
			message.Title = "Bestellung " + n.Number + " zurückgezogen"
			message.Text = "Der Kunde hat die Bestellung im Webshop zurückgezogen. Ein schon erstelltes Angebot wird nicht mehr gebraucht."
		}
		if err := w.notices.Send(ctx, message); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		failed = errors.Join(failed, w.repo.NoticeSent(ctx, n))
	}
	return failed
}

func positions(count int) string {
	if count == 1 {
		return "1 Position"
	}
	return fmt.Sprintf("%d Positionen", count)
}

// Mail sends what is due. A message is marked before it leaves, so a crash
// rather loses one than sending it twice.
func (w *ShopWorker) Mail(ctx context.Context) error {
	if w.mailer == nil || w.company == nil {
		return nil
	}
	company, err := w.company(ctx)
	if err != nil {
		return nil // no company, no shop: nothing can be due
	}
	mails, err := w.repo.ClaimMails(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, mail := range mails {
		sent, retry := false, false
		if mail.Order.Email != "" && mail.Order.TenantID == company.TenantID {
			subject, body := w.shopMail(company, mail)
			if retry, err = w.mailer.Send(ctx, mail.Order.TenantID, mail.Order.Email, subject, body); err == nil {
				sent = true
			} else {
				w.logger.Warn().Err(err).Str("order_id", mail.Order.ID.String()).Str("kind", mail.Kind).Bool("retry", retry).Msg("shop mail not sent")
			}
		}
		failed = errors.Join(failed, w.repo.FinishMail(ctx, mail.Order.ID, mail.Kind, sent, retry))
	}
	return failed
}

// shopMail writes the message. The confirmation of receipt goes to an address
// nobody has checked, therefore it repeats nothing the sender could word.
func (w *ShopWorker) shopMail(company *domain.ShopCompany, mail domain.ShopMail) (string, string) {
	o := mail.Order
	words := wordingFor(o.Language)
	what := words.what(&o)
	var b strings.Builder
	paragraph := func(text string) { b.WriteString("<p>" + text + "</p>") }
	paragraph(words.greeting)
	subject, text := words.received, words.receivedText
	switch mail.Kind {
	case domain.ShopMailConfirmed:
		subject, text = words.confirmed, words.confirmedText
	case domain.ShopMailRejected:
		subject, text = words.rejected, words.rejectedText
	}
	subject = fmt.Sprintf(subject, what, o.Number)
	paragraph(html.EscapeString(fmt.Sprintf(text, what, o.Number)))
	paragraph(fmt.Sprintf(words.period, words.span(o.StartsAt, o.EndsAt)))
	b.WriteString("<ul>")
	for _, item := range o.Items {
		b.WriteString("<li>" + fmt.Sprintf("%d × ", item.Quantity) + html.EscapeString(item.Name) + "</li>")
	}
	b.WriteString("</ul>")
	if o.PricesShown && o.TotalGross > 0 && mail.Kind != domain.ShopMailRejected {
		paragraph(html.EscapeString(words.price(&o)))
	}
	if o.Message != "" && mail.Kind != domain.ShopMailReceived {
		paragraph(strings.ReplaceAll(html.EscapeString(o.Message), "\n", "<br>"))
	}
	if w.publicURL != "" && o.Token != "" {
		link := html.EscapeString(w.publicURL + "/shop/bestellung#" + o.Token)
		paragraph(fmt.Sprintf(words.status, `<a href="`+link+`">`+link+`</a>`))
	}
	footer := []string{html.EscapeString(company.Name)}
	for _, line := range []string{company.Street, strings.TrimSpace(company.Zip + " " + company.City), company.Phone, company.Email} {
		if line != "" {
			footer = append(footer, html.EscapeString(line))
		}
	}
	paragraph(strings.Join(footer, "<br>"))
	return subject, b.String()
}

// Expire removes personal data from old orders that came to nothing.
func (w *ShopWorker) Expire(ctx context.Context) error {
	count, err := w.repo.Expire(ctx)
	if err == nil && count > 0 {
		w.logger.Info().Int64("orders", count).Msg("personal data removed from old shop orders")
	}
	return err
}
