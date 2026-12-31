package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// ExpenseInput enthält die Angaben zum Anlegen und Ändern. Fehlende Felder
// bleiben beim Ändern unverändert; eine leere Kennung entfernt die Zuordnung.
type ExpenseInput struct {
	ProjectID             *string `json:"project_id"`
	CategoryID            *string `json:"category_id"`
	ExpenseType           *string `json:"expense_type"`
	Description           *string `json:"description"`
	Amount                *int64  `json:"amount"`
	VATRate               *int    `json:"vat_rate"`
	TipAmount             *int64  `json:"tip_amount"`
	ExpenseDate           *string `json:"expense_date"`
	DueDate               *string `json:"due_date"`
	PaymentMethod         *string `json:"payment_method"`
	PaidDate              *string `json:"paid_date"`
	ReceiptNumber         *string `json:"receipt_number"`
	Vendor                *string `json:"vendor"`
	VendorVATID           *string `json:"vendor_vat_id"`
	VendorIBAN            *string `json:"vendor_iban"`
	BookingAccount        *string `json:"booking_account"`
	EntertainmentLocation *string `json:"entertainment_location"`
	EntertainmentReason   *string `json:"entertainment_reason"`
	EntertainmentGuests   *string `json:"entertainment_guests"`
	Notes                 *string `json:"notes"`
	// ReviewFields nennt unsicher gelesene Angaben; eine leere Liste bestätigt alle.
	ReviewFields *[]string `json:"review_fields"`
}

type ExpenseService struct {
	repo       domain.ExpenseRepository
	categories domain.ExpenseCategoryRepository
	logger     zerolog.Logger
}

func NewExpenseService(repo domain.ExpenseRepository, categories domain.ExpenseCategoryRepository, logger zerolog.Logger) *ExpenseService {
	return &ExpenseService{repo, categories, logger.With().Str("service", "expense").Logger()}
}

func (s *ExpenseService) Create(ctx context.Context, tenantID, userID uuid.UUID, input ExpenseInput) (*domain.Expense, error) {
	expense := &domain.Expense{
		ID: uuid.New(), TenantID: tenantID, CreatedBy: &userID,
		ExpenseType: domain.TypeInvoice, PaymentMethod: "bank_transfer", Currency: "EUR",
		Status: domain.StatusPending, ExpenseDate: domain.Today(),
	}
	if err := s.apply(ctx, expense, input); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, expense); err != nil {
		return nil, err
	}
	s.logger.Info().Str("expense_id", expense.ID.String()).Msg("expense created")
	return expense, nil
}

func (s *ExpenseService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Expense, error) {
	return s.repo.GetByID(ctx, id, tenantID)
}

func (s *ExpenseService) List(ctx context.Context, tenantID uuid.UUID, filter domain.ExpenseFilter) ([]*domain.Expense, int64, error) {
	if err := checkPeriod(filter); err != nil {
		return nil, 0, err
	}
	return s.repo.List(ctx, tenantID, filter)
}

// Summary rechnet die Belege des Zeitraums zusammen; ohne Angabe gilt das laufende Jahr.
func (s *ExpenseService) Summary(ctx context.Context, tenantID uuid.UUID, filter domain.ExpenseFilter) (*domain.ExpenseSummary, error) {
	year := time.Now().Format("2006")
	if filter.From == "" && filter.To == "" && filter.ProjectID == nil {
		filter.From, filter.To = year+"-01-01", year+"-12-31"
	}
	if err := checkPeriod(filter); err != nil {
		return nil, err
	}
	return s.repo.Summary(ctx, tenantID, filter)
}

// TaxYear stellt die Belege für die Einnahmen-Überschuss-Rechnung eines Jahres zusammen.
func (s *ExpenseService) TaxYear(ctx context.Context, tenantID uuid.UUID, year int) (*domain.TaxYear, error) {
	if year < 2000 || year > 2099 {
		return nil, domain.Invalid("Bitte ein gültiges Jahr angeben.")
	}
	return s.repo.TaxYear(ctx, tenantID, year)
}

func checkPeriod(filter domain.ExpenseFilter) error {
	if filter.From != "" && !domain.ValidDate(filter.From) || filter.To != "" && !domain.ValidDate(filter.To) {
		return domain.Invalid("Der Zeitraum ist ungültig.")
	}
	if filter.From != "" && filter.To != "" && filter.From > filter.To {
		return domain.Invalid("Der Beginn des Zeitraums liegt nach dem Ende.")
	}
	return nil
}

// Update ändert einen Beleg. Ein abgelehnter Beleg wird dadurch wieder offen.
func (s *ExpenseService) Update(ctx context.Context, id, tenantID uuid.UUID, input ExpenseInput) (*domain.Expense, error) {
	return s.change(ctx, id, tenantID, func(expense *domain.Expense) error {
		if err := expense.CanEdit(); err != nil {
			return err
		}
		if expense.Status == domain.StatusRejected {
			if err := expense.Reopen(); err != nil {
				return err
			}
		}
		return s.apply(ctx, expense, input)
	})
}

func (s *ExpenseService) Approve(ctx context.Context, id, tenantID, approverID uuid.UUID) (*domain.Expense, error) {
	return s.change(ctx, id, tenantID, func(e *domain.Expense) error { return e.Approve(approverID, time.Now()) })
}

func (s *ExpenseService) Reject(ctx context.Context, id, tenantID uuid.UUID, reason string) (*domain.Expense, error) {
	return s.change(ctx, id, tenantID, func(e *domain.Expense) error { return e.Reject(reason) })
}

func (s *ExpenseService) Reopen(ctx context.Context, id, tenantID uuid.UUID) (*domain.Expense, error) {
	return s.change(ctx, id, tenantID, (*domain.Expense).Reopen)
}

// Cancel storniert einen freigegebenen Beleg; er bleibt mit Grund erhalten.
func (s *ExpenseService) Cancel(ctx context.Context, id, tenantID, userID uuid.UUID, reason string) (*domain.Expense, error) {
	return s.change(ctx, id, tenantID, func(e *domain.Expense) error { return e.Cancel(userID, reason, time.Now()) })
}

// MarkPaid trägt den Zahltag eines freigegebenen Belegs einmalig nach.
func (s *ExpenseService) MarkPaid(ctx context.Context, id, tenantID uuid.UUID, date string) (*domain.Expense, error) {
	return s.change(ctx, id, tenantID, func(e *domain.Expense) error { return e.MarkPaid(date) })
}

func (s *ExpenseService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	expense, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return err
	}
	if expense.Booked() {
		return domain.Conflict("Freigegebene Belege sind festgeschrieben und können nicht gelöscht werden. Bitte stornieren.")
	}
	return s.repo.Delete(ctx, id, tenantID)
}

func (s *ExpenseService) change(ctx context.Context, id, tenantID uuid.UUID, fn func(*domain.Expense) error) (*domain.Expense, error) {
	expense, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	previous := expense.Status
	if err := fn(expense); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, expense, previous); err != nil {
		return nil, err
	}
	s.logger.Info().Str("expense_id", id.String()).Str("status", expense.Status).Msg("expense updated")
	return expense, nil
}

func (s *ExpenseService) apply(ctx context.Context, e *domain.Expense, in ExpenseInput) error {
	set(&e.ExpenseType, in.ExpenseType)
	set(&e.Description, in.Description)
	set(&e.Amount, in.Amount)
	set(&e.VATRate, in.VATRate)
	set(&e.TipAmount, in.TipAmount)
	set(&e.ExpenseDate, in.ExpenseDate)
	set(&e.DueDate, in.DueDate)
	set(&e.PaymentMethod, in.PaymentMethod)
	set(&e.PaidDate, in.PaidDate)
	set(&e.ReceiptNumber, in.ReceiptNumber)
	set(&e.Vendor, in.Vendor)
	set(&e.VendorVATID, in.VendorVATID)
	set(&e.VendorIBAN, in.VendorIBAN)
	set(&e.BookingAccount, in.BookingAccount)
	set(&e.EntertainmentLocation, in.EntertainmentLocation)
	set(&e.EntertainmentReason, in.EntertainmentReason)
	set(&e.EntertainmentGuests, in.EntertainmentGuests)
	set(&e.Notes, in.Notes)
	set(&e.ReviewFields, in.ReviewFields)
	if err := setID(&e.ProjectID, in.ProjectID, "Ungültiges Projekt."); err != nil {
		return err
	}
	if err := setID(&e.CategoryID, in.CategoryID, "Ungültige Kategorie."); err != nil {
		return err
	}
	if in.CategoryID != nil && e.CategoryID != nil {
		if _, err := s.categories.GetByID(ctx, *e.CategoryID, e.TenantID); err != nil {
			return err
		}
	}
	return e.Normalize()
}

func set[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

func setID(target **uuid.UUID, value *string, message string) error {
	if value == nil {
		return nil
	}
	if *value == "" {
		*target = nil
		return nil
	}
	id, err := uuid.Parse(*value)
	if err != nil {
		return domain.Invalid(message)
	}
	*target = &id
	return nil
}
