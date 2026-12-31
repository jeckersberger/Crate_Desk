package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// IncomingService nimmt E-Rechnungen an und macht daraus Ausgaben.
type IncomingService struct {
	repo     domain.IncomingInvoiceRepository
	expenses *ExpenseService
	logger   zerolog.Logger
}

func NewIncomingService(repo domain.IncomingInvoiceRepository, expenses *ExpenseService, logger zerolog.Logger) *IncomingService {
	return &IncomingService{repo, expenses, logger.With().Str("service", "incoming-invoice").Logger()}
}

// Upload liest die Datei vollständig, bevor sie gespeichert wird; was sich nicht
// lesen lässt, wird mit Begründung abgelehnt.
func (s *IncomingService) Upload(ctx context.Context, tenantID, userID uuid.UUID, name string, content []byte) (*domain.IncomingInvoice, error) {
	if len(content) == 0 {
		return nil, domain.Invalid("Die Datei ist leer.")
	}
	if len(content) > domain.MaxReceiptBytes {
		return nil, apperrors.New("BODY_TOO_LARGE", "Die Datei darf höchstens 10 MB groß sein.", http.StatusRequestEntityTooLarge)
	}
	received, err := einvoice.Read(content)
	if err != nil {
		return nil, apperrors.New("UNREADABLE_INVOICE", "Die Datei kann nicht als E-Rechnung gelesen werden: "+err.Error()+".", http.StatusUnprocessableEntity)
	}
	d, sum := received.Document, sha256.Sum256(content)
	invoice := &domain.IncomingInvoice{
		ID: uuid.New(), TenantID: tenantID, CreatedBy: &userID, FileName: cleanFileName(name), FileSize: len(content), MimeType: "application/xml",
		Number: d.Number, Seller: d.Seller.Name, IssueDate: d.IssueDate, DueDate: d.DueDate, Gross: d.Totals.Gross, Currency: d.Currency, TypeCode: d.TypeCode,
		SHA256: hex.EncodeToString(sum[:]), Content: content, Document: d,
	}
	if received.FromPDF {
		invoice.MimeType = "application/pdf"
	}
	for label, value := range map[string]string{"Die Rechnungsnummer": d.Number, "Der Rechnungssteller": d.Seller.Name} {
		if err := domain.CheckText(label, value, 500); err != nil {
			return nil, err
		}
	}
	if err := domain.CheckText("Die Belegart", d.TypeCode, 10); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, invoice); err != nil {
		return nil, err
	}
	s.logger.Info().Str("incoming_id", invoice.ID.String()).Int("bytes", len(content)).Msg("e-invoice stored")
	return s.GetByID(ctx, invoice.ID, tenantID)
}

func (s *IncomingService) List(ctx context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.IncomingInvoice, int64, error) {
	return s.repo.List(ctx, tenantID, page, perPage)
}

func (s *IncomingService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.IncomingInvoice, error) {
	invoice, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	invoice.Warnings, invoice.Blocked = invoice.Document.Check(), domain.AdoptBlocker(invoice.Document)
	return invoice, nil
}

func (s *IncomingService) Download(ctx context.Context, id, tenantID uuid.UUID) (*domain.IncomingInvoice, error) {
	return s.repo.GetContent(ctx, id, tenantID)
}

// AdoptInput sind die Angaben, die in der E-Rechnung nicht stehen.
type AdoptInput struct {
	CategoryID     *string `json:"category_id"`
	ProjectID      *string `json:"project_id"`
	BookingAccount *string `json:"booking_account"`
}

// Adopt übernimmt die Rechnung als Ausgabe, bei mehreren Steuersätzen als mehrere.
func (s *IncomingService) Adopt(ctx context.Context, id, tenantID, userID uuid.UUID, input AdoptInput) (*domain.IncomingInvoice, error) {
	invoice, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if len(invoice.ExpenseIDs) > 0 {
		return nil, domain.Conflict("Diese Rechnung wurde bereits als Ausgabe übernommen.")
	}
	if invoice.Blocked != "" {
		return nil, domain.Conflict(invoice.Blocked)
	}
	expenses := domain.ExpensesFrom(invoice.Document)
	for _, expense := range expenses {
		expense.ID, expense.TenantID, expense.CreatedBy = uuid.New(), tenantID, &userID
		if err := s.expenses.apply(ctx, expense, ExpenseInput{CategoryID: input.CategoryID, ProjectID: input.ProjectID, BookingAccount: input.BookingAccount}); err != nil {
			var appErr *apperrors.AppError
			if errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusNotFound {
				return nil, domain.Invalid("Die Kategorie gibt es nicht mehr.")
			}
			return nil, err
		}
	}
	if err := s.repo.Adopt(ctx, id, tenantID, expenses); err != nil {
		return nil, err
	}
	s.logger.Info().Str("incoming_id", id.String()).Int("expenses", len(expenses)).Msg("e-invoice adopted")
	return s.GetByID(ctx, id, tenantID)
}

func (s *IncomingService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	invoice, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return err
	}
	if len(invoice.ExpenseIDs) > 0 {
		return domain.Conflict("Zu dieser Rechnung gibt es Ausgaben. Bitte zuerst die Ausgaben löschen.")
	}
	return s.repo.Delete(ctx, id, tenantID)
}
