package application

import (
	"context"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

type ReceiptService struct {
	receipts domain.ExpenseReceiptRepository
	expenses domain.ExpenseRepository
	logger   zerolog.Logger
}

func NewReceiptService(receipts domain.ExpenseReceiptRepository, expenses domain.ExpenseRepository, logger zerolog.Logger) *ReceiptService {
	return &ReceiptService{receipts, expenses, logger.With().Str("service", "expense-receipt").Logger()}
}

// AddReceipt speichert den Dateiinhalt. Der Typ ergibt sich aus dem Inhalt,
// nicht aus Dateiname oder Angabe des Browsers.
func (s *ReceiptService) AddReceipt(ctx context.Context, expenseID, tenantID, userID uuid.UUID, name string, content []byte) (*domain.ExpenseReceipt, error) {
	if _, err := s.expenses.GetByID(ctx, expenseID, tenantID); err != nil {
		return nil, err
	}
	mimeType, err := domain.ReceiptType(content)
	if err != nil {
		return nil, err
	}
	receipt := &domain.ExpenseReceipt{
		ID: uuid.New(), ExpenseID: expenseID, TenantID: tenantID, UploadedBy: &userID,
		FileName: cleanFileName(name), FileSize: len(content), MimeType: mimeType, Content: content, Available: true,
	}
	if err := s.receipts.Create(ctx, receipt); err != nil {
		return nil, err
	}
	s.logger.Info().Str("receipt_id", receipt.ID.String()).Int("bytes", receipt.FileSize).Msg("receipt stored")
	return receipt, nil
}

func (s *ReceiptService) ListReceipts(ctx context.Context, expenseID, tenantID uuid.UUID) ([]*domain.ExpenseReceipt, error) {
	if _, err := s.expenses.GetByID(ctx, expenseID, tenantID); err != nil {
		return nil, err
	}
	return s.receipts.ListByExpense(ctx, expenseID, tenantID)
}

func (s *ReceiptService) Download(ctx context.Context, id, expenseID, tenantID uuid.UUID) (*domain.ExpenseReceipt, error) {
	return s.receipts.GetContent(ctx, id, expenseID, tenantID)
}

func (s *ReceiptService) Delete(ctx context.Context, id, expenseID, tenantID uuid.UUID) error {
	expense, err := s.expenses.GetByID(ctx, expenseID, tenantID)
	if err != nil {
		return err
	}
	if err := expense.CanEdit(); err != nil {
		return err
	}
	return s.receipts.Delete(ctx, id, expenseID, tenantID)
}

func cleanFileName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.TrimSpace(strings.Map(func(char rune) rune {
		if unicode.IsControl(char) || char == unicode.ReplacementChar {
			return -1
		}
		return char
	}, name))
	if runes := []rune(name); len(runes) > 200 {
		name = string(runes[len(runes)-200:])
	}
	if name == "" {
		return "Beleg"
	}
	return name
}
