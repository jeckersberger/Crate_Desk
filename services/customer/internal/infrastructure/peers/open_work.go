// Package peers fragt Projekt- und Rechnungsdienst nach Vorgängen eines Kunden.
package peers

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/peer"
	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

// OpenWork implements domain.OpenWork.
type OpenWork struct {
	*peer.PersonalData // Projekte
	invoices           *peer.Client
}

func FromEnv() *OpenWork {
	return New(peer.FromEnv("PROJECT_BASE_URL", "http://cratedesk-project:8003", "Die Projektverwaltung"),
		peer.FromEnv("INVOICE_BASE_URL", "http://cratedesk-invoice:8006", "Die Rechnungsverwaltung"))
}

func New(projects, invoices *peer.Client) *OpenWork {
	return &OpenWork{PersonalData: peer.NewPersonalData(projects, "/api/v1/projects"), invoices: invoices}
}

type document struct {
	ID            uuid.UUID `json:"id"`
	InvoiceNumber string    `json:"invoice_number"`
	QuoteNumber   string    `json:"quote_number"`
	ValidUntil    string    `json:"valid_until"`
}

func (o *OpenWork) Invoices(ctx context.Context, authorization string, customerID uuid.UUID) ([]personaldata.Item, error) {
	var items []personaldata.Item
	today := time.Now().Format("2006-01-02")
	for _, query := range []struct{ kind, path, status, name, reason string }{
		{"invoice", "invoices", "draft", "Rechnung", "Entwurf – bitte festschreiben oder löschen"},
		{"invoice", "invoices", "open", "Rechnung", "Noch nicht vollständig bezahlt"},
		{"quote", "quotes", "draft", "Angebot", "Entwurf – bitte abschließen oder löschen"},
		{"quote", "quotes", "sent", "Angebot", "Verschickt und noch nicht beantwortet"},
	} {
		var found []document
		if _, err := o.invoices.Get(ctx, "/api/v1/"+query.path+"?per_page=50&status="+query.status+"&customer_id="+customerID.String(), authorization, &found); err != nil {
			return nil, err
		}
		for _, entry := range found {
			// Ein abgelaufenes Angebot kann niemand mehr annehmen.
			if query.status == "sent" && entry.ValidUntil != "" && entry.ValidUntil < today {
				continue
			}
			label := strings.TrimSpace(query.name + " " + entry.InvoiceNumber + entry.QuoteNumber)
			items = append(items, personaldata.Item{Kind: query.kind, ID: entry.ID, Label: label, Reason: query.reason})
		}
	}
	return items, nil
}
