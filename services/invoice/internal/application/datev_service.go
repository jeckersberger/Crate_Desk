package application

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"golang.org/x/text/encoding/charmap"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// DatevExportRequest nennt den Zeitraum des Exports (JJJJ-MM-TT).
type DatevExportRequest struct {
	FromDate string
	ToDate   string
}

// DatevFile ist ein fertiger Buchungsstapel. Review zählt Buchungen, für die es
// kein eindeutiges Erlöskonto gibt; ihr Buchungstext beginnt mit "PRÜFEN".
type DatevFile struct {
	Name     string
	Data     []byte
	Bookings int
	Review   int
}

const datevNothingToBook = "Im gewählten Zeitraum gibt es keine abgeschlossenen Rechnungen."

// DatevService erzeugt Buchungsstapel und verwaltet die Debitorenkonten.
type DatevService struct {
	store  domain.Store
	logger zerolog.Logger
	now    func() time.Time
}

// NewDatevService creates a new DatevService.
func NewDatevService(store domain.Store, logger zerolog.Logger) *DatevService {
	return &DatevService{store: store, logger: logger.With().Str("service", "datev").Logger(), now: nowBerlin}
}

// Export bucht jede Rechnung des Zeitraums je Steuersatz auf Debitor und Erlöskonto, dazu
// das im Zeitraum gewährte Skonto.
func (s *DatevService) Export(ctx context.Context, tenantID uuid.UUID, req DatevExportRequest) (*DatevFile, error) {
	from, to, err := exportPeriod(req)
	if err != nil {
		return nil, err
	}
	settings, err := s.GetSettings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if !settings.Configured {
		return nil, badRequest(datevSettingsMissing)
	}
	// Belegdaten enthalten nur Tag und Monat; das Jahr ergibt sich aus dem Wirtschaftsjahr.
	yearStart := fiscalYearStart(from, settings.FiscalYearStartMonth)
	if yearEnd := yearStart.AddDate(1, 0, -1); to.After(yearEnd) {
		return nil, badRequest("Ein Export darf nur ein Wirtschaftsjahr umfassen (%s bis %s).", yearStart.Format("02.01.2006"), yearEnd.Format("02.01.2006"))
	}
	invoices, err := s.loadInvoices(ctx, tenantID, req)
	if err != nil {
		return nil, err
	}
	discounts, err := s.loadDiscounts(ctx, tenantID, req)
	if err != nil {
		return nil, err
	}
	if len(invoices) == 0 && len(discounts) == 0 {
		return nil, badRequest(datevNothingToBook)
	}
	billed := slices.Clone(invoices)
	for _, granted := range discounts {
		billed = append(billed, granted.invoice)
	}
	settings, accounts, err := s.debtorAccounts(ctx, tenantID, billed)
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	writeDatevHeader(&buffer, settings, s.now(), yearStart, from, to)
	file := &DatevFile{Name: fmt.Sprintf("EXTF_Buchungsstapel_%s_%s.csv", from.Format("20060102"), to.Format("20060102"))}
	originals := map[uuid.UUID]*domain.Invoice{}
	for _, inv := range invoices {
		originals[inv.ID] = inv
	}
	for _, inv := range invoices {
		if err := s.bookInvoice(ctx, &buffer, file, inv, originals, settings, accounts[customerKey(inv)]); err != nil {
			return nil, err
		}
	}
	for _, granted := range discounts {
		if err := s.bookDiscount(ctx, &buffer, file, granted, settings, accounts[customerKey(granted.invoice)]); err != nil {
			return nil, err
		}
	}
	if file.Bookings == 0 {
		return nil, badRequest(datevNothingToBook)
	}
	if file.Data, err = charmap.Windows1252.NewEncoder().Bytes(buffer.Bytes()); err != nil {
		return nil, fmt.Errorf("datev: encode: %w", err)
	}
	s.logger.Info().Str("tenant_id", tenantID.String()).Int("bookings", file.Bookings).Int("review", file.Review).Msg("DATEV export generated")
	return file, nil
}

func exportPeriod(req DatevExportRequest) (from, to time.Time, err error) {
	if err = validateDate("Das Von-Datum", req.FromDate, true); err != nil {
		return
	}
	if err = validateDate("Das Bis-Datum", req.ToDate, true); err != nil {
		return
	}
	if req.ToDate < req.FromDate {
		err = badRequest("Das Bis-Datum darf nicht vor dem Von-Datum liegen.")
		return
	}
	from, _ = time.Parse(isoDate, req.FromDate)
	to, _ = time.Parse(isoDate, req.ToDate)
	return
}

func fiscalYearStart(day time.Time, startMonth int) time.Time {
	year := day.Year()
	if int(day.Month()) < startMonth {
		year--
	}
	return time.Date(year, time.Month(startMonth), 1, 0, 0, 0, 0, time.UTC)
}

// bookInvoice schreibt je Steuersatz eine Zeile. Rechnungen stehen im Soll des
// Debitors, Gutschriften und Stornorechnungen im Haben.
func (s *DatevService) bookInvoice(ctx context.Context, buffer *bytes.Buffer, file *DatevFile, inv *domain.Invoice, known map[uuid.UUID]*domain.Invoice, settings *domain.DatevSettings, account int64) error {
	repos := s.store.Repos()
	items, err := repos.Items.ListByInvoice(ctx, inv.ID, inv.TenantID)
	if err != nil {
		return err
	}
	text, bookedType := invoiceTitle(inv.InvoiceType)+" "+inv.InvoiceNumber, inv.InvoiceType
	if inv.InvoiceType == domain.InvoiceTypeReversal && inv.OriginalInvoiceID != nil {
		original := known[*inv.OriginalInvoiceID]
		if original == nil {
			if original, err = repos.Invoices.GetByID(ctx, *inv.OriginalInvoiceID, inv.TenantID); err != nil {
				return err
			}
		}
		if original.InvoiceType == domain.InvoiceTypeProforma {
			return nil // Proforma wird nicht gebucht, ihr Storno also auch nicht.
		}
		text, bookedType = "Storno "+inv.InvoiceNumber+" zu "+original.InvoiceNumber, original.InvoiceType
	}
	for _, group := range domain.InvoiceVatGroups(inv, items) {
		amount := group.Net + group.Vat
		if bookedType == domain.InvoiceTypeCreditNote {
			amount = -amount
		}
		if amount == 0 {
			continue
		}
		booking := datevBooking{amount: max(amount, -amount), debit: amount > 0, debtorAccount: account, date: inv.InvoiceDate, number: inv.InvoiceNumber, text: text + " " + inv.CustomerName}
		if booking.amount > datevMaxAmount {
			return badRequest("Der Betrag von %s ist für das DATEV-Format zu groß.", inv.InvoiceNumber)
		}
		writeGroup(buffer, file, settings, revenueFor(inv, group.Rate, settings.ChartOfAccounts), group.Rate, booking)
	}
	return nil
}

// loadInvoices liefert alle abgeschlossenen Belege des Zeitraums. Stornierte
// Rechnungen werden mitgebucht, ihre Stornorechnung gleicht sie aus. Entwürfe
// und Proforma gehören nicht in die Buchhaltung.
func (s *DatevService) loadInvoices(ctx context.Context, tenantID uuid.UUID, req DatevExportRequest) ([]*domain.Invoice, error) {
	const pageSize = 1000
	var result []*domain.Invoice
	for page := 1; ; page++ {
		invoices, total, err := s.store.Repos().Invoices.List(ctx, tenantID, domain.InvoiceFilter{Page: page, PerPage: pageSize, From: req.FromDate, To: req.ToDate, Today: Today()})
		if err != nil {
			return nil, err
		}
		for _, inv := range invoices {
			if inv.Status != domain.StatusDraft && inv.InvoiceType != domain.InvoiceTypeProforma {
				result = append(result, inv)
			}
		}
		if int64(page*pageSize) >= total {
			break
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].InvoiceDate != result[j].InvoiceDate {
			return result[i].InvoiceDate < result[j].InvoiceDate
		}
		return result[i].InvoiceNumber < result[j].InvoiceNumber
	})
	return result, nil
}
