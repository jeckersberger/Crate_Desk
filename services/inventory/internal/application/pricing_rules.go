package application

import (
	"context"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// PriceRuleInput holds the editable fields of a price rule. Fields that are
// missing in the request keep their value; null clears the optional ones.
type PriceRuleInput struct {
	EquipmentID       *uuid.UUID `json:"equipment_id"`
	CategoryID        *uuid.UUID `json:"category_id"`
	BasePriceDay      int64      `json:"base_price_day"`
	BasePriceWeek     *int64     `json:"base_price_week"`
	UseCompanyFactors bool       `json:"use_company_factors"`
	// Pointers: decoding into a filled slice would mix old and new values.
	Tiers          *[]domain.DurationTier `json:"tiers"`
	QuantityTiers  *[]domain.QuantityTier `json:"quantity_tiers"`
	SeasonStart    *string                `json:"season_start"` // YYYY-MM-DD
	SeasonEnd      *string                `json:"season_end"`
	SeasonAdjustBP int64                  `json:"season_adjust_bp"`
	IsActive       *bool                  `json:"is_active"`
}

func inputFrom(rule *domain.PriceRule) PriceRuleInput {
	input := PriceRuleInput{
		BasePriceDay: rule.BasePriceDay, UseCompanyFactors: rule.UseCompanyFactors, SeasonAdjustBP: rule.SeasonAdjustBP,
		SeasonStart: formatDate(rule.SeasonStart), SeasonEnd: formatDate(rule.SeasonEnd),
	}
	// Copies, so that a rejected change never touches the loaded rule.
	if rule.EquipmentID != nil {
		id := *rule.EquipmentID
		input.EquipmentID = &id
	}
	if rule.CategoryID != nil {
		id := *rule.CategoryID
		input.CategoryID = &id
	}
	if rule.BasePriceWeek != nil {
		price := *rule.BasePriceWeek
		input.BasePriceWeek = &price
	}
	return input
}

func (input PriceRuleInput) apply(rule *domain.PriceRule) error {
	start, err := parseSeason(input.SeasonStart)
	if err != nil {
		return err
	}
	end, err := parseSeason(input.SeasonEnd)
	if err != nil {
		return err
	}
	rule.EquipmentID, rule.CategoryID = input.EquipmentID, input.CategoryID
	rule.BasePriceDay, rule.BasePriceWeek = input.BasePriceDay, input.BasePriceWeek
	rule.UseCompanyFactors = input.UseCompanyFactors
	rule.SeasonStart, rule.SeasonEnd, rule.SeasonAdjustBP = start, end, input.SeasonAdjustBP
	if input.Tiers != nil {
		rule.Tiers = *input.Tiers
	}
	if input.QuantityTiers != nil {
		rule.QuantityTiers = *input.QuantityTiers
	}
	if input.IsActive != nil {
		rule.IsActive = *input.IsActive
	}
	return nil
}

func formatDate(date *time.Time) *string {
	if date == nil {
		return nil
	}
	text := date.Format(priceDate)
	return &text
}

func parseSeason(text *string) (*time.Time, error) {
	if text == nil || *text == "" {
		return nil, nil
	}
	date, err := time.Parse(priceDate, *text)
	if err != nil {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte Beginn und Ende der Saison als Datum angeben.")
	}
	return &date, nil
}

// CreatePriceRule creates a new price rule for one device or one category.
func (s *PricingService) CreatePriceRule(ctx context.Context, tenantID uuid.UUID, input PriceRuleInput) (*domain.PriceRule, error) {
	rule := &domain.PriceRule{ID: uuid.New(), TenantID: tenantID, IsActive: true}
	if err := input.apply(rule); err != nil {
		return nil, err
	}
	if err := rule.Validate(); err != nil {
		return nil, err
	}
	if err := s.rules.Create(ctx, rule); err != nil {
		return nil, err
	}
	s.logger.Info().Str("rule_id", rule.ID.String()).Str("tenant_id", tenantID.String()).Msg("price rule created")
	return rule, nil
}

// UpdatePriceRule changes the fields that merge sets on the stored values.
func (s *PricingService) UpdatePriceRule(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, merge func(*PriceRuleInput) error) (*domain.PriceRule, error) {
	rule, err := s.rules.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	input := inputFrom(rule)
	if err := merge(&input); err != nil {
		return nil, err
	}
	if err := input.apply(rule); err != nil {
		return nil, err
	}
	if err := rule.Validate(); err != nil {
		return nil, err
	}
	if err := s.rules.Update(ctx, rule); err != nil {
		return nil, err
	}
	s.logger.Info().Str("rule_id", id.String()).Str("tenant_id", tenantID.String()).Msg("price rule updated")
	return rule, nil
}

// ListPriceRules returns paginated price rules for a tenant.
func (s *PricingService) ListPriceRules(ctx context.Context, tenantID uuid.UUID, filter domain.PriceRuleFilter) ([]*domain.PriceRule, int64, error) {
	filter.Page, filter.PerPage = max(filter.Page, 1), max(filter.PerPage, 1)
	return s.rules.List(ctx, tenantID, filter)
}

// DeletePriceRule removes a rule; the next one in the order applies again.
func (s *PricingService) DeletePriceRule(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	if err := s.rules.Delete(ctx, id, tenantID); err != nil {
		return err
	}
	s.logger.Info().Str("rule_id", id.String()).Str("tenant_id", tenantID.String()).Msg("price rule deleted")
	return nil
}

// Factors returns the company-wide duration factors.
func (s *PricingService) Factors(ctx context.Context, tenantID uuid.UUID) ([]domain.DurationTier, error) {
	return s.rules.Factors(ctx, tenantID)
}

// SaveFactors replaces the company-wide duration factors; an empty table switches them off.
func (s *PricingService) SaveFactors(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, factors []domain.DurationTier) ([]domain.DurationTier, error) {
	sorted, err := domain.ValidateFactors(factors)
	if err != nil {
		return nil, err
	}
	if err := s.rules.SaveFactors(ctx, tenantID, userID, sorted); err != nil {
		return nil, err
	}
	s.logger.Info().Str("tenant_id", tenantID.String()).Int("factors", len(sorted)).Msg("price factors saved")
	return sorted, nil
}

// BillingDay returns how the company counts rental days.
func (s *PricingService) BillingDay(ctx context.Context, tenantID uuid.UUID) (string, error) {
	return s.rules.BillingDay(ctx, tenantID)
}

// SaveBillingDay changes the counting for all prices calculated from now on.
// Saved quotes and invoices keep their prices.
func (s *PricingService) SaveBillingDay(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, mode string) error {
	if mode != rental.BillingCalendar && mode != rental.BillingHours24 {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Bitte „Kalendertage“ oder „24-Stunden-Miettag“ wählen.")
	}
	if err := s.rules.SaveBillingDay(ctx, tenantID, userID, mode); err != nil {
		return err
	}
	s.logger.Info().Str("tenant_id", tenantID.String()).Str("billing_day", mode).Msg("billing day saved")
	return nil
}
