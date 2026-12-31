package application

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/doctext"
	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/receipt"
)

// Reading ist der Vorschlag für eine neue Ausgabe; gespeichert wird dabei nichts.
type Reading struct {
	*receipt.Result
	// CategoryID und BookingAccount stammen von der letzten Ausgabe desselben Lieferanten.
	CategoryID     *uuid.UUID `json:"category_id"`
	BookingAccount string     `json:"booking_account"`
	KnownVendor    bool       `json:"known_vendor"`
	// DuplicateID ist eine Ausgabe, die vermutlich schon zu diesem Beleg gehört.
	DuplicateID *uuid.UUID `json:"duplicate_id"`
	// EInvoice meldet, dass die Datei eine vollständige E-Rechnung enthält.
	EInvoice bool `json:"e_invoice"`
}

// TextReader liest den Text einer Datei; im Betrieb ist es doctext.Read.
type TextReader func(ctx context.Context, content []byte) (doctext.Document, error)

type ReadingService struct {
	read     TextReader
	expenses domain.ExpenseRepository
	vendors  domain.VendorHistory
	logger   zerolog.Logger
}

func NewReadingService(read TextReader, expenses domain.ExpenseRepository, vendors domain.VendorHistory, logger zerolog.Logger) *ReadingService {
	return &ReadingService{read, expenses, vendors, logger.With().Str("service", "receipt-reading").Logger()}
}

// Read liest einen Beleg auf diesem Server und schlägt die Angaben der Ausgabe vor.
func (s *ReadingService) Read(ctx context.Context, tenantID uuid.UUID, content []byte) (*Reading, error) {
	kind, err := domain.ReceiptType(content)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	doc, err := s.read(ctx, content)
	switch {
	case errors.Is(err, doctext.ErrUnavailable):
		return nil, apperrors.New("READER_MISSING", "Auf diesem Server fehlt die Texterkennung. Bitte die Angaben von Hand eintragen.", http.StatusServiceUnavailable)
	case errors.Is(err, doctext.ErrUnreadable) || err == nil && len(doc.Lines) == 0:
		return nil, apperrors.New("RECEIPT_UNREADABLE", "Auf dem Beleg wurde kein Text erkannt. Bitte ein schärferes Foto wählen oder die Angaben von Hand eintragen.", http.StatusUnprocessableEntity)
	case err != nil:
		return nil, err
	}
	today, err := time.Parse("2006-01-02", domain.Today())
	if err != nil {
		return nil, err
	}
	reading := &Reading{Result: receipt.Read(doc, today)}
	if kind == "application/pdf" {
		_, err := einvoice.Read(content)
		reading.EInvoice = err == nil
	}
	if err := s.addHistory(ctx, tenantID, reading); err != nil {
		return nil, err
	}
	s.logger.Info().Bool("scanned", doc.Scanned).Int("unsure", len(reading.Unsure)).Dur("duration", time.Since(started)).Msg("receipt read")
	return reading, nil
}

// addHistory nutzt frühere Ausgaben: Ein bekannter Lieferant braucht keine
// Prüfung mehr, und derselbe Beleg soll nicht zweimal erfasst werden.
func (s *ReadingService) addHistory(ctx context.Context, tenantID uuid.UUID, reading *Reading) error {
	last, err := s.vendors.LastFromVendor(ctx, tenantID, reading.VendorIBAN, reading.VendorVATID, reading.Vendor)
	if err != nil {
		return err
	}
	if last != nil {
		reading.Vendor, reading.KnownVendor = last.Vendor, true
		reading.CategoryID, reading.BookingAccount = last.CategoryID, last.BookingAccount
		reading.Sure("vendor")
	}
	if reading.Amount == 0 {
		return nil
	}
	filters := []domain.ExpenseFilter{}
	if reading.ReceiptNumber != "" {
		filters = append(filters, domain.ExpenseFilter{Query: reading.ReceiptNumber, PerPage: 20})
	}
	if reading.ExpenseDate != "" {
		filters = append(filters, domain.ExpenseFilter{From: reading.ExpenseDate, To: reading.ExpenseDate, PerPage: 50})
	}
	for _, filter := range filters {
		found, _, err := s.expenses.List(ctx, tenantID, filter)
		if err != nil {
			return err
		}
		for _, other := range found {
			open := other.Status == domain.StatusPending || other.Status == domain.StatusApproved
			if open && other.Amount == reading.Amount {
				reading.DuplicateID = &other.ID
				return nil
			}
		}
	}
	return nil
}
