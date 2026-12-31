package domain

import (
	"context"

	"github.com/google/uuid"
)

// QuoteAnswer ist eine Kundenantwort, von der die Firma noch nichts weiß.
type QuoteAnswer struct {
	QuoteID, TenantID                       uuid.UUID
	Number, CustomerName, Response, Message string
}

// OverdueSummary zählt die überfälligen Rechnungen einer Firma.
type OverdueSummary struct {
	TenantID uuid.UUID
	Count    int
	Oldest   string // Fälligkeit der ältesten Rechnung (YYYY-MM-DD)
}

// NoticeRepository liest für Hinweise über alle Firmen; jede Zeile nennt ihre Firma.
type NoticeRepository interface {
	OpenAnswers(ctx context.Context) ([]QuoteAnswer, error)
	AnswerNotified(ctx context.Context, quoteID, tenantID uuid.UUID) error
	Overdue(ctx context.Context, today string) ([]OverdueSummary, error)
}
