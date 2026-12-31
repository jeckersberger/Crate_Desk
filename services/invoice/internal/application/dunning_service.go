package application

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// CreateReminderRequest erstellt und versendet eine Mahnung. Ohne Stufe gilt die
// nächste Stufe, ohne Zustellart wird sie als manuell zugestellt erfasst.
type CreateReminderRequest struct {
	InvoiceID uuid.UUID `json:"invoice_id"`
	Level     string    `json:"level"`
	Notes     string    `json:"notes"`
	Delivery  string    `json:"delivery"`
}

// UpdateDunningConfigRequest ändert Fristen (Tage) und Gebühren (Cent).
type UpdateDunningConfigRequest struct {
	ReminderDays *int   `json:"reminder_days"`
	Dunning1Days *int   `json:"dunning1_days"`
	Dunning2Days *int   `json:"dunning2_days"`
	ReminderFee  *int64 `json:"reminder_fee"`
	Dunning1Fee  *int64 `json:"dunning1_fee"`
	Dunning2Fee  *int64 `json:"dunning2_fee"`
	AutoSend     *bool  `json:"auto_send"`
}

// DunningService enthält die Anwendungsfälle des Mahnwesens.
type DunningService struct {
	store   domain.Store
	company CompanyProvider
	mailer  Mailer
	logger  zerolog.Logger
	design  *Designer
}

// NewDunningService erzeugt den Dienst.
func NewDunningService(store domain.Store, company CompanyProvider, mailer Mailer, logger zerolog.Logger) *DunningService {
	return &DunningService{store: store, company: company, mailer: mailer, logger: logger.With().Str("service", "dunning").Logger()}
}

// GetOverdueInvoices listet überfällige Rechnungen mit der nächsten fälligen Stufe.
// SuggestedLevel ist leer, solange noch keine Stufe fällig ist.
func (s *DunningService) GetOverdueInvoices(ctx context.Context, tenantID uuid.UUID) ([]*domain.OverdueInvoice, error) {
	repos := s.store.Repos()
	config, err := s.GetConfig(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	today := Today()
	invoices, err := repos.Dunning.ListOverdue(ctx, tenantID, today)
	if err != nil {
		return nil, err
	}
	result := make([]*domain.OverdueInvoice, 0, len(invoices))
	for _, inv := range invoices {
		entries, err := repos.Dunning.ListByInvoice(ctx, inv.ID, tenantID)
		if err != nil {
			return nil, err
		}
		overdue := &domain.OverdueInvoice{Invoice: inv, DaysOverdue: daysBetween(inv.DueDate, today)}
		sinceLast := -1
		for _, entry := range entries {
			switch {
			case entry.Status == domain.DunningStatusPending:
				overdue.HasPending = true
			case entry.Status == domain.DunningStatusSent && entry.SentAt != nil:
				overdue.LastLevel = entry.Level
				sinceLast = daysBetween(entry.SentAt.In(berlin).Format(isoDate), today)
			}
		}
		if next := domain.NextDunningLevel(entries); !overdue.HasPending && next != "" && config.Due(next, overdue.DaysOverdue, sinceLast) {
			overdue.SuggestedLevel, overdue.SuggestedFee = next, config.FeeForLevel(next)
		}
		result = append(result, overdue)
	}
	return result, nil
}

// ListPending liefert vorgemerkte, noch nicht versendete Mahnungen.
func (s *DunningService) ListPending(ctx context.Context, tenantID uuid.UUID) ([]*domain.DunningEntry, error) {
	return s.store.Repos().Dunning.ListPending(ctx, tenantID)
}

func validDelivery(delivery string) error {
	if delivery != domain.DeliveryEmail && delivery != domain.DeliveryManual {
		return badRequest("Die Zustellart muss E-Mail oder manuell sein.")
	}
	return nil
}

// CreateReminder erstellt eine Mahnung und stellt sie im selben Schritt zu.
// Schlägt der Versand fehl, wird nichts gespeichert.
func (s *DunningService) CreateReminder(ctx context.Context, tenantID uuid.UUID, req CreateReminderRequest, authorization string) (*domain.DunningEntry, error) {
	if req.Delivery == "" {
		req.Delivery = domain.DeliveryManual
	}
	if err := validDelivery(req.Delivery); err != nil {
		return nil, err
	}
	if err := validateLength("Die Notiz", req.Notes, maxShortLength); err != nil {
		return nil, err
	}
	config, err := s.GetConfig(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var entry *domain.DunningEntry
	err = s.store.InTx(ctx, func(repos domain.Repositories) error {
		inv, err := repos.Invoices.GetByIDForUpdate(ctx, req.InvoiceID, tenantID)
		if err != nil {
			return err
		}
		if entry, err = newEntry(ctx, repos, inv, config, req.Level, req.Notes); err != nil {
			return err
		}
		return s.deliver(ctx, repos, inv, entry, req.Delivery, authorization)
	})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

func newEntry(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, config *domain.DunningConfig, level, notes string) (*domain.DunningEntry, error) {
	if !inv.IsOpen() || inv.DueDate == "" || inv.DueDate >= Today() {
		return nil, conflict("Nur offene, überfällige Rechnungen können angemahnt werden.")
	}
	entries, err := repos.Dunning.ListByInvoice(ctx, inv.ID, inv.TenantID)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Status == domain.DunningStatusPending {
			return nil, conflict("Für diese Rechnung ist bereits eine Mahnung vorgemerkt.")
		}
	}
	next := domain.NextDunningLevel(entries)
	if next == "" {
		return nil, conflict("Alle Mahnstufen wurden bereits versendet.")
	}
	if level == "" {
		level = next
	}
	if levelIndex(level) < 0 {
		return nil, badRequest("Die Mahnstufe ist unbekannt.")
	}
	if levelIndex(level) < levelIndex(next) {
		return nil, conflict("Diese Mahnstufe wurde bereits versendet.")
	}
	entry := &domain.DunningEntry{ID: uuid.New(), TenantID: inv.TenantID, InvoiceID: inv.ID, Level: level, FeeCents: config.FeeForLevel(level),
		Status: domain.DunningStatusPending, Notes: notes, InvoiceNumber: inv.InvoiceNumber, CustomerName: inv.CustomerName,
		CustomerEmail: inv.CustomerEmail, Remaining: inv.Remaining()}
	return entry, repos.Dunning.Create(ctx, entry)
}

func levelIndex(level string) int {
	for i, known := range domain.DunningLevels {
		if known == level {
			return i
		}
	}
	return -1
}

// deliver versendet innerhalb der Transaktion: Die gesperrte Rechnung verhindert
// doppelten Versand, ein Fehler macht den Eintrag rückgängig.
func (s *DunningService) deliver(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, entry *domain.DunningEntry, delivery, authorization string) error {
	if !inv.IsOpen() {
		return conflict("Die Rechnung ist nicht mehr offen. Bitte die vorgemerkte Mahnung verwerfen.")
	}
	now := time.Now().UTC()
	entry.Status, entry.SentAt, entry.Delivery = domain.DunningStatusSent, &now, delivery
	if delivery == domain.DeliveryEmail {
		if inv.CustomerEmail == "" {
			return badRequest("Beim Kunden ist keine E-Mail-Adresse hinterlegt.")
		}
		entry.SentTo = inv.CustomerEmail
	}
	if err := repos.Dunning.Update(ctx, entry); err != nil {
		return err
	}
	if inv.Status != domain.StatusOverdue {
		if err := repos.Invoices.UpdateStatus(ctx, inv.ID, inv.TenantID, domain.StatusOverdue); err != nil {
			return err
		}
	}
	if delivery != domain.DeliveryEmail && s.design == nil {
		return nil
	}
	issuer, letter, err := s.renderLetter(ctx, inv, entry, authorization, false)
	if err != nil {
		return err
	}
	if s.design != nil {
		if err := repos.Layouts.SaveLetter(ctx, inv.TenantID, entry.ID, letter); err != nil {
			return err
		}
	}
	if delivery != domain.DeliveryEmail {
		return nil
	}
	invoicePDF, err := renderInvoice(ctx, repos, s.company, s.design, inv, authorization)
	if err != nil {
		return err
	}
	html, err := RenderDunningEmailHTML(inv, entry, issuer.Name)
	if err != nil {
		return err
	}
	return s.mailer.Send(ctx, authorization, Mail{
		To: inv.CustomerEmail, Subject: inLanguage(inv.Language).dunningSubject(entry.Level, inv.InvoiceNumber, issuer.Name), HTML: html,
		Attachments: []Attachment{{Filename: "Mahnung_" + inv.InvoiceNumber + ".pdf", Data: letter}, {Filename: inv.InvoiceNumber + ".pdf", Data: invoicePDF}},
	})
}

func (s *DunningService) renderLetter(ctx context.Context, inv *domain.Invoice, entry *domain.DunningEntry, authorization string, legacy bool) (*domain.Issuer, []byte, error) {
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, nil, err
	}
	data := DunningPDFData{Invoice: inv, Entry: entry, Company: *issuer, Date: Today()}
	if s.design != nil && !legacy {
		raw, err := s.design.dunningLetter(ctx, data, authorization, entry.Status == domain.DunningStatusSent)
		return issuer, raw, err
	}
	var buffer bytes.Buffer
	if err := GenerateDunningPDF(&buffer, data); err != nil {
		return nil, nil, fmt.Errorf("render dunning pdf: %w", err)
	}
	return issuer, buffer.Bytes(), nil
}

// withEntry sperrt Rechnung und Mahnung in fester Reihenfolge.
func (s *DunningService) withEntry(ctx context.Context, id, tenantID uuid.UUID, fn func(domain.Repositories, *domain.Invoice, *domain.DunningEntry) error) (*domain.DunningEntry, error) {
	var entry *domain.DunningEntry
	err := s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if entry, err = repos.Dunning.GetForUpdate(ctx, id, tenantID); err != nil {
			return err
		}
		if entry.Status != domain.DunningStatusPending {
			return conflict("Diese Mahnung wurde bereits versendet oder verworfen.")
		}
		inv, err := repos.Invoices.GetByIDForUpdate(ctx, entry.InvoiceID, tenantID)
		if err != nil {
			return err
		}
		return fn(repos, inv, entry)
	})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

// SendEntry versendet eine vorgemerkte Mahnung.
func (s *DunningService) SendEntry(ctx context.Context, id, tenantID uuid.UUID, delivery, authorization string) (*domain.DunningEntry, error) {
	if err := validDelivery(delivery); err != nil {
		return nil, err
	}
	return s.withEntry(ctx, id, tenantID, func(repos domain.Repositories, inv *domain.Invoice, entry *domain.DunningEntry) error {
		return s.deliver(ctx, repos, inv, entry, delivery, authorization)
	})
}

// CancelEntry verwirft eine vorgemerkte Mahnung.
func (s *DunningService) CancelEntry(ctx context.Context, id, tenantID uuid.UUID) (*domain.DunningEntry, error) {
	return s.withEntry(ctx, id, tenantID, func(repos domain.Repositories, _ *domain.Invoice, entry *domain.DunningEntry) error {
		entry.Status = domain.DunningStatusCancelled
		return repos.Dunning.Update(ctx, entry)
	})
}

// LetterPDF liefert das Mahnschreiben zum Ausdrucken.
func (s *DunningService) LetterPDF(ctx context.Context, id, tenantID uuid.UUID, authorization string) (string, []byte, error) {
	var inv *domain.Invoice
	var entry *domain.DunningEntry
	err := s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if entry, err = repos.Dunning.GetForUpdate(ctx, id, tenantID); err != nil {
			return err
		}
		inv, err = repos.Invoices.GetByID(ctx, entry.InvoiceID, tenantID)
		return err
	})
	if err != nil {
		return "", nil, err
	}
	if stored, err := s.store.Repos().Layouts.Letter(ctx, tenantID, id); err != nil || stored != nil {
		return "Mahnung_" + inv.InvoiceNumber, stored, err
	}
	// Früher versendete Schreiben behalten ihr bisheriges Aussehen.
	_, raw, err := s.renderLetter(ctx, inv, entry, authorization, entry.Status == domain.DunningStatusSent)
	return "Mahnung_" + inv.InvoiceNumber, raw, err
}

// ListByInvoice returns all dunning entries for a given invoice.
func (s *DunningService) ListByInvoice(ctx context.Context, invoiceID, tenantID uuid.UUID) ([]*domain.DunningEntry, error) {
	return s.store.Repos().Dunning.ListByInvoice(ctx, invoiceID, tenantID)
}

// GetConfig liefert die Einstellungen oder die Vorgaben, wenn noch keine gespeichert sind.
func (s *DunningService) GetConfig(ctx context.Context, tenantID uuid.UUID) (*domain.DunningConfig, error) {
	config, err := s.store.Repos().Dunning.GetConfig(ctx, tenantID)
	if isNotFound(err) {
		return &domain.DunningConfig{ID: uuid.New(), TenantID: tenantID, ReminderDays: 7, Dunning1Days: 14, Dunning2Days: 28, Dunning1Fee: 500, Dunning2Fee: 1000}, nil
	}
	return config, err
}

// UpdateConfig speichert Fristen, Gebühren und den automatischen Versand.
func (s *DunningService) UpdateConfig(ctx context.Context, tenantID uuid.UUID, req UpdateDunningConfigRequest) (*domain.DunningConfig, error) {
	config, err := s.GetConfig(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	pick(&config.ReminderDays, req.ReminderDays)
	pick(&config.Dunning1Days, req.Dunning1Days)
	pick(&config.Dunning2Days, req.Dunning2Days)
	pick(&config.ReminderFee, req.ReminderFee)
	pick(&config.Dunning1Fee, req.Dunning1Fee)
	pick(&config.Dunning2Fee, req.Dunning2Fee)
	pick(&config.AutoSend, req.AutoSend)
	if config.ReminderDays < 1 || config.Dunning1Days <= config.ReminderDays || config.Dunning2Days <= config.Dunning1Days || config.Dunning2Days > 365 {
		return nil, badRequest("Die Fristen müssen aufsteigend sein (Erinnerung vor 1. Mahnung vor 2. Mahnung, höchstens 365 Tage).")
	}
	for _, fee := range []int64{config.ReminderFee, config.Dunning1Fee, config.Dunning2Fee} {
		if fee < 0 || fee > 10_000 {
			return nil, badRequest("Mahngebühren müssen zwischen 0 und 100 Euro liegen.")
		}
	}
	if err := s.store.Repos().Dunning.UpsertConfig(ctx, config); err != nil {
		return nil, err
	}
	return config, nil
}

// RunDunningCheck ist der Mahnlauf: Für jede fällige Stufe entsteht eine
// vorgemerkte Mahnung. Bei aktiviertem Autoversand geht sie direkt per E-Mail raus;
// misslingt das, bleibt sie vorgemerkt.
func (s *DunningService) RunDunningCheck(ctx context.Context, tenantID uuid.UUID, authorization string) ([]*domain.DunningEntry, error) {
	config, err := s.GetConfig(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	overdue, err := s.GetOverdueInvoices(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	created := []*domain.DunningEntry{}
	for _, candidate := range overdue {
		if candidate.SuggestedLevel == "" {
			continue
		}
		var entry *domain.DunningEntry
		err := s.store.InTx(ctx, func(repos domain.Repositories) error {
			inv, err := repos.Invoices.GetByIDForUpdate(ctx, candidate.Invoice.ID, tenantID)
			if err != nil {
				return err
			}
			entry, err = newEntry(ctx, repos, inv, config, candidate.SuggestedLevel, fmt.Sprintf("Mahnlauf: %d Tage überfällig", candidate.DaysOverdue))
			return err
		})
		if err != nil {
			return nil, err
		}
		if config.AutoSend && entry.CustomerEmail != "" {
			if sent, err := s.SendEntry(ctx, entry.ID, tenantID, domain.DeliveryEmail, authorization); err != nil {
				s.logger.Warn().Err(err).Str("entry_id", entry.ID.String()).Msg("automatic dunning mail failed")
			} else {
				entry = sent
			}
		}
		created = append(created, entry)
	}
	return created, nil
}
