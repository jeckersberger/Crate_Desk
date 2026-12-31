package domain

// NumberPrefix liefert den Nummernkreis eines Rechnungstyps.
func NumberPrefix(invoiceType string) (string, bool) {
	prefix, ok := map[string]string{
		InvoiceTypeInvoice: "RE", InvoiceTypeCreditNote: "GS", InvoiceTypeReversal: "ST",
		InvoiceTypeProforma: "PF", InvoiceTypeAdvance: "AR", InvoiceTypePartial: "TR",
		InvoiceTypeFinal: "SR",
	}[invoiceType]
	return prefix, ok
}

// PayableTypes sind Rechnungstypen, die eine Forderung begründen.
var PayableTypes = []string{InvoiceTypeInvoice, InvoiceTypePartial, InvoiceTypeAdvance, InvoiceTypeFinal}

// OpenStatuses sind Status, in denen eine Forderung offen sein kann.
var OpenStatuses = []string{StatusFinalized, StatusSent, StatusPartialPaid, StatusOverdue}

func contains(list []string, value string) bool {
	for _, entry := range list {
		if entry == value {
			return true
		}
	}
	return false
}

// IsOpen meldet, ob auf die Rechnung noch gezahlt werden kann.
func (i *Invoice) IsOpen() bool {
	return contains(PayableTypes, i.InvoiceType) && contains(OpenStatuses, i.Status) && i.Remaining() > 0
}

// Remaining ist der offene Betrag in Cent nach Zahlungen, Skonto und Gutschriften.
func (i *Invoice) Remaining() int64 {
	return i.TotalGross - i.AmountPaid - i.AmountCredited - i.AmountDiscounted
}

// CanCredit meldet, ob zu der Rechnung eine Gutschrift möglich ist.
func (i *Invoice) CanCredit() bool {
	return contains(PayableTypes, i.InvoiceType) && i.CanDeliver()
}

// CanReverse meldet, ob die Rechnung storniert werden kann.
func (i *Invoice) CanReverse() bool {
	return i.InvoiceType != InvoiceTypeReversal && (contains(OpenStatuses, i.Status) || i.Status == StatusPaid)
}

// CanDeliver meldet, ob die Rechnung versendet werden darf.
func (i *Invoice) CanDeliver() bool { return i.Status != StatusDraft && i.Status != StatusCancelled }

var quoteTransitions = map[string][]string{
	QuoteStatusDraft:    {QuoteStatusSent, QuoteStatusCancelled},
	QuoteStatusSent:     {QuoteStatusAccepted, QuoteStatusDeclined, QuoteStatusExpired, QuoteStatusCancelled, QuoteStatusDraft},
	QuoteStatusAccepted: {QuoteStatusCancelled},
	QuoteStatusDeclined: {QuoteStatusDraft, QuoteStatusCancelled},
	QuoteStatusExpired:  {QuoteStatusDraft, QuoteStatusCancelled},
}

// IsQuoteStatus prüft einen Statuswert.
func IsQuoteStatus(status string) bool {
	_, known := quoteTransitions[status]
	return known || status == QuoteStatusCancelled
}

// CanTransition prüft den Statuswechsel eines Angebots.
func (q *Quote) CanTransition(target string) bool {
	return q.ConvertedInvoiceID == nil && contains(quoteTransitions[q.Status], target)
}

// DunningLevels ist die feste Reihenfolge der Mahnstufen.
var DunningLevels = []string{DunningLevelReminder, DunningLevelDunning1, DunningLevelDunning2, DunningLevelDunning3}

// NextDunningLevel liefert die Stufe nach der höchsten bereits erreichten.
func NextDunningLevel(entries []*DunningEntry) string {
	next := 0
	for _, entry := range entries {
		if entry.Status == DunningStatusCancelled {
			continue
		}
		for i, level := range DunningLevels {
			if entry.Level == level && i+1 > next {
				next = i + 1
			}
		}
	}
	if next >= len(DunningLevels) {
		return ""
	}
	return DunningLevels[next]
}

// FeeForLevel liefert die Gebühr einer Stufe; die dritte Mahnung nutzt die der zweiten.
func (c *DunningConfig) FeeForLevel(level string) int64 {
	switch level {
	case DunningLevelReminder:
		return c.ReminderFee
	case DunningLevelDunning1:
		return c.Dunning1Fee
	case DunningLevelDunning2, DunningLevelDunning3:
		return c.Dunning2Fee
	}
	return 0
}

// Due prüft, ob eine Stufe nach Verzugstagen fällig ist. daysSinceLast ist -1,
// wenn noch keine Mahnung existiert; sonst muss der Abstand der Stufen eingehalten sein.
func (c *DunningConfig) Due(level string, daysOverdue, daysSinceLast int) bool {
	var threshold, gap int
	switch level {
	case DunningLevelReminder:
		threshold = c.ReminderDays
	case DunningLevelDunning1:
		threshold, gap = c.Dunning1Days, c.Dunning1Days-c.ReminderDays
	case DunningLevelDunning2:
		threshold, gap = c.Dunning2Days, c.Dunning2Days-c.Dunning1Days
	case DunningLevelDunning3:
		gap = c.Dunning2Days - c.Dunning1Days
		threshold = c.Dunning2Days + gap
	default:
		return false
	}
	return daysOverdue >= threshold && (daysSinceLast < 0 || daysSinceLast >= gap)
}
