package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Notices meldet der Firma Kundenantworten und überfällige Rechnungen. Beide Arten
// gehen nur an Administratoren und Manager; darüber wacht der Benachrichtigungsdienst.
type Notices struct {
	repo   domain.NoticeRepository
	sender notify.Sender
}

func NewNotices(repo domain.NoticeRepository, sender notify.Sender) *Notices {
	return &Notices{repo: repo, sender: sender}
}

// Answers meldet jede neue Kundenantwort. Was nicht zugestellt wurde, bleibt offen
// und ist beim nächsten Lauf wieder dabei; die feste Kennung verhindert Doppelte.
func (n *Notices) Answers(ctx context.Context) error {
	open, err := n.repo.OpenAnswers(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, answer := range open {
		if err := n.sender.Send(ctx, answerNotice(answer)); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		failed = errors.Join(failed, n.repo.AnswerNotified(ctx, answer.QuoteID, answer.TenantID))
	}
	return failed
}

func answerNotice(answer domain.QuoteAnswer) notify.Message {
	verb := "angenommen"
	if answer.Response == domain.QuoteStatusDeclined {
		verb = "abgelehnt"
	}
	text := fmt.Sprintf("%s hat das Angebot %s.", answer.CustomerName, verb)
	if answer.Message != "" {
		text += " Nachricht: " + answer.Message
	}
	return notify.Message{ID: notify.ID("quote_answered", answer.QuoteID.String()), TenantID: answer.TenantID, Type: "quote_answered",
		Title: fmt.Sprintf("Angebot %s %s", answer.Number, verb), Text: text, ReferenceID: &answer.QuoteID, ReferenceType: "quote"}
}

// Overdue implements notify.Daily: ein Hinweis je Firma und Tag, ohne Beträge.
func (n *Notices) Overdue(ctx context.Context, day string) ([]notify.Message, error) {
	companies, err := n.repo.Overdue(ctx, day)
	if err != nil {
		return nil, err
	}
	messages := make([]notify.Message, 0, len(companies))
	for _, company := range companies {
		title := fmt.Sprintf("%d Rechnungen sind überfällig", company.Count)
		if company.Count == 1 {
			title = "1 Rechnung ist überfällig"
		}
		messages = append(messages, notify.Message{ID: notify.ID("invoices_overdue", company.TenantID.String(), day), TenantID: company.TenantID, Type: "invoices_overdue",
			Title: title, Text: "Die älteste war am " + formatDate(company.Oldest) + " fällig. Im Mahnwesen können Sie erinnern oder mahnen.", ReferenceType: "dunning"})
	}
	return messages, nil
}
