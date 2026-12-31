package application

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// RecurringInput enthält die Angaben zum Anlegen und Ändern; fehlende Felder bleiben unverändert.
type RecurringInput struct {
	Name          *string `json:"name"`
	CategoryID    *string `json:"category_id"`
	Amount        *int64  `json:"amount"`
	VATRate       *int    `json:"vat_rate"`
	Vendor        *string `json:"vendor"`
	PaymentMethod *string `json:"payment_method"`
	Frequency     *string `json:"frequency"`
	NextDate      *string `json:"next_date"`
	IsActive      *bool   `json:"is_active"`
}

// RecurringService verwaltet wiederkehrende Ausgaben und legt fällige an.
type RecurringService struct {
	repo       domain.RecurringExpenseRepository
	categories domain.ExpenseCategoryRepository
	logger     zerolog.Logger
}

func NewRecurringService(repo domain.RecurringExpenseRepository, categories domain.ExpenseCategoryRepository, logger zerolog.Logger) *RecurringService {
	return &RecurringService{repo, categories, logger.With().Str("service", "recurring").Logger()}
}

func (s *RecurringService) Create(ctx context.Context, tenantID uuid.UUID, input RecurringInput) (*domain.RecurringExpense, error) {
	rec := &domain.RecurringExpense{ID: uuid.New(), TenantID: tenantID, Frequency: "monthly", PaymentMethod: "bank_transfer", IsActive: true}
	if err := s.apply(ctx, rec, input); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return nil, fmt.Errorf("create recurring expense: %w", err)
	}
	s.logger.Info().Str("recurring_id", rec.ID.String()).Msg("recurring expense created")
	return s.bookNow(ctx, rec)
}

func (s *RecurringService) List(ctx context.Context, tenantID uuid.UUID, filter domain.RecurringExpenseFilter) ([]*domain.RecurringExpense, int64, error) {
	return s.repo.List(ctx, tenantID, filter)
}

// Update ändert eine Vorlage. Bereits angelegte Ausgaben bleiben, wie sie sind.
func (s *RecurringService) Update(ctx context.Context, id, tenantID uuid.UUID, input RecurringInput) (*domain.RecurringExpense, error) {
	var rec *domain.RecurringExpense
	err := s.repo.Change(ctx, id, tenantID, func(current *domain.RecurringExpense) error {
		rec = current
		return s.apply(ctx, rec, input)
	})
	if err != nil {
		return nil, err
	}
	return s.bookNow(ctx, rec)
}

// Delete entfernt die Vorlage; aus ihr entstandene Ausgaben bleiben erhalten.
func (s *RecurringService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	return s.repo.Delete(ctx, id, tenantID)
}

func (s *RecurringService) apply(ctx context.Context, rec *domain.RecurringExpense, input RecurringInput) error {
	resumed, before := !rec.IsActive && input.IsActive != nil && *input.IsActive, rec.NextDate
	set(&rec.Name, input.Name)
	set(&rec.Amount, input.Amount)
	set(&rec.VATRate, input.VATRate)
	set(&rec.Vendor, input.Vendor)
	set(&rec.PaymentMethod, input.PaymentMethod)
	set(&rec.Frequency, input.Frequency)
	set(&rec.IsActive, input.IsActive)
	// Ein unveränderter Termin behält den gewünschten Monatstag (31. statt 28.).
	if input.NextDate != nil && *input.NextDate != rec.NextDate {
		if err := rec.Reschedule(*input.NextDate, domain.Today()); err != nil {
			return err
		}
	}
	if err := setID(&rec.CategoryID, input.CategoryID, "Ungültige Kategorie."); err != nil {
		return err
	}
	if input.CategoryID != nil && rec.CategoryID != nil {
		if _, err := s.categories.GetByID(ctx, *rec.CategoryID, rec.TenantID); err != nil {
			return err
		}
	}
	if err := rec.Validate(); err != nil {
		return err
	}
	if resumed && rec.NextDate == before {
		rec.Skip(domain.Today())
	}
	return nil
}

// bookNow legt einen schon fälligen Termin sofort an, damit niemand auf den nächsten Lauf wartet.
// Scheitert das, ist die Vorlage trotzdem gespeichert und der Lauf holt es nach.
func (s *RecurringService) bookNow(ctx context.Context, rec *domain.RecurringExpense) (*domain.RecurringExpense, error) {
	if !rec.IsActive || rec.NextDate > domain.Today() {
		return rec, nil
	}
	if _, err := s.repo.BookDue(ctx, rec.ID, rec.TenantID, domain.Today()); err != nil {
		s.logger.Error().Err(err).Str("recurring_id", rec.ID.String()).Msg("recurring expense not booked")
		return rec, nil
	}
	return s.repo.GetByID(ctx, rec.ID, rec.TenantID)
}

// RunDue legt alle fälligen Ausgaben an. Ein Fehler bei einer Vorlage hält die anderen nicht auf.
func (s *RecurringService) RunDue(ctx context.Context) (created int) {
	today := domain.Today()
	due, err := s.repo.ListDue(ctx, today)
	if err != nil {
		s.logger.Error().Err(err).Msg("due recurring expenses not readable")
		return 0
	}
	for _, rec := range due {
		count, err := s.repo.BookDue(ctx, rec.ID, rec.TenantID, today)
		if err != nil {
			s.logger.Error().Err(err).Str("recurring_id", rec.ID.String()).Msg("recurring expense not booked")
			continue
		}
		created += count
	}
	if created > 0 {
		s.logger.Info().Int("created", created).Msg("recurring expenses booked")
	}
	return created
}

// Run prüft beim Start und danach regelmäßig, bis der Dienst endet.
func (s *RecurringService) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		s.RunDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
