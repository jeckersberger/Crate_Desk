package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const (
	priceDate     = "2006-01-02" // one device, asked by days
	maxPriceLines = 500
)

// PriceCalculationRequest asks for the price of one piece of equipment.
type PriceCalculationRequest struct {
	EquipmentID uuid.UUID `json:"-"`
	Days        int       `json:"days"`
	Quantity    int       `json:"quantity"`
	Date        string    `json:"date"` // first day, YYYY-MM-DD, default today
}

// PriceLineRequest is one line of a document: a device or a set. Both bounds are
// a date (the last day is included) or an exact time in RFC 3339.
type PriceLineRequest struct {
	EquipmentID *uuid.UUID `json:"equipment_id,omitempty"`
	BundleID    *uuid.UUID `json:"bundle_id,omitempty"`
	// EquipmentTypeID prices any pieces of a type.
	EquipmentTypeID *uuid.UUID `json:"equipment_type_id,omitempty"`
	Quantity        int        `json:"quantity"`
	StartDate       string     `json:"start_date"`
	EndDate         string     `json:"end_date"`
}

// PriceBatchRequest prices all lines of a document at once.
type PriceBatchRequest struct {
	CustomerID *uuid.UUID         `json:"customer_id,omitempty"`
	Lines      []PriceLineRequest `json:"lines"`
}

// PricedLine answers the line at the same position. A line without a price
// carries a message, so one missing price does not block the document.
type PricedLine struct {
	EquipmentID     *uuid.UUID          `json:"equipment_id,omitempty"`
	BundleID        *uuid.UUID          `json:"bundle_id,omitempty"`
	EquipmentTypeID *uuid.UUID          `json:"equipment_type_id,omitempty"`
	Name            string              `json:"name"`
	// Unit, Category, Contents and Consumable describe the line on a document.
	Unit       string `json:"unit"`
	Category   string `json:"category"`
	Contents   string `json:"contents"`
	Consumable bool   `json:"consumable"`
	Priced          bool                `json:"priced"`
	Message         string              `json:"message,omitempty" translate:"true"`
	Price           *domain.PriceResult `json:"price,omitempty"`
}

type PriceBatchResult struct {
	CustomerDiscountBP int64        `json:"customer_discount_bp"`
	Lines              []PricedLine `json:"lines"`
}

// PricePreviewRequest tries out a rule or a factor table before it is saved.
type PricePreviewRequest struct {
	Rule *PriceRuleInput `json:"rule,omitempty"`
	// Factors replaces the saved company factors, also inside the rule.
	Factors   *[]domain.DurationTier `json:"factors,omitempty"`
	DayPrice  int64                  `json:"day_price"`
	WeekPrice int64                  `json:"week_price"`
	Quantity  int                    `json:"quantity"`
	StartDate string                 `json:"start_date"`
	EndDate   string                 `json:"end_date"`
	// BillingDay tries out a way of counting before it is saved.
	BillingDay string `json:"billing_day,omitempty"`
}

// PricingService implements price rules and price calculation.
type PricingService struct {
	rules     domain.PriceRuleRepository
	customers domain.CustomerDiscounts
	logger    zerolog.Logger
}

// NewPricingService constructs a new PricingService.
func NewPricingService(rules domain.PriceRuleRepository, customers domain.CustomerDiscounts, logger zerolog.Logger) *PricingService {
	return &PricingService{rules: rules, customers: customers, logger: logger.With().Str("service", "pricing").Logger()}
}

// Calculate prices one piece of equipment.
func (s *PricingService) Calculate(ctx context.Context, tenantID uuid.UUID, req PriceCalculationRequest) (*domain.PriceResult, error) {
	query := domain.PriceQuery{Start: time.Now().UTC(), Days: req.Days, Quantity: req.Quantity}
	if req.Days == 0 {
		query.Days = 1
	}
	if req.Quantity == 0 {
		query.Quantity = 1
	}
	if req.Date != "" {
		var err error
		if query.Start, err = time.Parse(priceDate, req.Date); err != nil {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte ein gültiges Datum angeben.")
		}
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}
	basis, err := s.rules.LoadBasis(ctx, tenantID, []uuid.UUID{req.EquipmentID}, nil)
	if err != nil {
		return nil, err
	}
	return basis.EquipmentPrice(req.EquipmentID, query)
}

// CalculateBatch prices all lines of a document with one set of queries.
func (s *PricingService) CalculateBatch(ctx context.Context, tenantID uuid.UUID, authorization string, req PriceBatchRequest) (*PriceBatchResult, error) {
	if len(req.Lines) == 0 || len(req.Lines) > maxPriceLines {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte zwischen 1 und 500 Positionen berechnen.")
	}
	mode, err := s.rules.BillingDay(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	queries := make([]domain.PriceQuery, len(req.Lines))
	var equipmentIDs, bundleIDs, typeIDs []uuid.UUID
	for i, line := range req.Lines {
		named := 0
		for _, id := range []*uuid.UUID{line.EquipmentID, line.BundleID, line.EquipmentTypeID} {
			if id != nil {
				named++
			}
		}
		if named != 1 {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Jede Position braucht entweder ein Gerät, einen Gerätetyp oder ein Set.")
		}
		if queries[i], err = priceQuery(line.StartDate, line.EndDate, line.Quantity, mode); err != nil {
			return nil, err
		}
		switch {
		case line.EquipmentID != nil:
			equipmentIDs = append(equipmentIDs, *line.EquipmentID)
		case line.EquipmentTypeID != nil:
			typeIDs = append(typeIDs, *line.EquipmentTypeID)
		default:
			bundleIDs = append(bundleIDs, *line.BundleID)
		}
	}
	var types map[uuid.UUID]domain.PricedType
	if len(typeIDs) > 0 {
		if types, err = s.rules.LoadTypes(ctx, tenantID, typeIDs); err != nil {
			return nil, err
		}
		for _, kind := range types {
			equipmentIDs = append(equipmentIDs, kind.Pieces...)
		}
	}

	result := &PriceBatchResult{Lines: make([]PricedLine, len(req.Lines))}
	if req.CustomerID != nil {
		discount, err := s.customers.CustomerDiscount(ctx, authorization, tenantID, *req.CustomerID)
		if err != nil {
			return nil, err
		}
		result.CustomerDiscountBP = discount
	}
	basis, err := s.rules.LoadBasis(ctx, tenantID, equipmentIDs, bundleIDs)
	if err != nil {
		return nil, err
	}
	basis.Types = types
	for i, line := range req.Lines {
		queries[i].DiscountBP = result.CustomerDiscountBP
		answer := PricedLine{EquipmentID: line.EquipmentID, BundleID: line.BundleID, EquipmentTypeID: line.EquipmentTypeID}
		switch {
		case line.EquipmentID != nil:
			answer.describe(basis, basis.Equipment[*line.EquipmentID])
			answer.Price, err = basis.EquipmentPrice(*line.EquipmentID, queries[i])
		case line.EquipmentTypeID != nil:
			answer.describe(basis, types[*line.EquipmentTypeID].Item)
			answer.Price, err = basis.TypePrice(*line.EquipmentTypeID, queries[i])
		default:
			bundle := basis.Bundles[*line.BundleID]
			answer.describe(basis, domain.PricedItem{Name: bundle.Name, CategoryID: bundle.Main().CategoryID, Unit: "Set"})
			answer.Contents = bundle.Contents()
			answer.Price, err = basis.BundlePrice(*line.BundleID, queries[i])
		}
		if answer.Priced = err == nil; err != nil {
			if answer.Message, err = unpricedMessage(err); err != nil {
				return nil, err
			}
		}
		result.Lines[i] = answer
	}
	return result, nil
}

func (l *PricedLine) describe(basis *domain.PriceBasis, item domain.PricedItem) {
	l.Name, l.Unit, l.Consumable, l.Category = item.Name, item.Unit, item.Consumable, basis.RootCategory(item.CategoryID)
	if l.Unit == "" {
		l.Unit = "Stück"
	}
}

// DayRate is the price of one day when the whole price is exactly that many
// days. With tiers, weeks or seasons there is none, and documents show only the total.
func (l *PricedLine) DayRate() int64 {
	if !l.Priced || l.Consumable || l.Price.UnitPrice != l.Price.BasePricePerDay*int64(l.Price.Days) {
		return 0
	}
	return l.Price.BasePricePerDay
}

// unpricedMessage keeps the expected reasons in the line and passes real failures on.
func unpricedMessage(err error) (string, error) {
	var known *apperrors.AppError
	switch {
	case errors.Is(err, domain.ErrEquipmentNotFound):
		return "Dieses Gerät gibt es nicht (mehr).", nil
	case errors.Is(err, domain.ErrEquipmentTypeNotFound):
		return "Diesen Gerätetyp gibt es nicht (mehr).", nil
	case errors.Is(err, domain.ErrBundleNotFound):
		return "Dieses Set gibt es nicht (mehr).", nil
	case errors.As(err, &known) && known.HTTPStatus < http.StatusInternalServerError:
		return known.Message, nil
	}
	return "", err
}

// Preview calculates with unsaved rules or factors; it changes nothing.
func (s *PricingService) Preview(ctx context.Context, tenantID uuid.UUID, req PricePreviewRequest) (*domain.PriceResult, error) {
	mode := req.BillingDay
	if mode == "" {
		var err error
		if mode, err = s.rules.BillingDay(ctx, tenantID); err != nil {
			return nil, err
		}
	} else if mode != rental.BillingCalendar && mode != rental.BillingHours24 {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte „Kalendertage“ oder „24-Stunden-Miettag“ wählen.")
	}
	query, err := priceQuery(req.StartDate, req.EndDate, req.Quantity, mode)
	if err != nil {
		return nil, err
	}
	if req.DayPrice < 0 || req.DayPrice > domain.MaxPriceCents || req.WeekPrice < 0 || req.WeekPrice > domain.MaxPriceCents {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Tages- und Wochenpreis müssen zwischen 0 und 10.000.000 Euro liegen.")
	}
	basis := &domain.PriceBasis{}
	if req.Factors != nil {
		basis.Factors, err = domain.ValidateFactors(*req.Factors)
	} else {
		basis.Factors, err = s.rules.Factors(ctx, tenantID)
	}
	if err != nil {
		return nil, err
	}
	id := uuid.New()
	item := domain.PricedItem{DayPrice: req.DayPrice, WeekPrice: req.WeekPrice}
	basis.Equipment = map[uuid.UUID]domain.PricedItem{id: item}
	if req.Rule == nil {
		return basis.EquipmentPrice(id, query)
	}
	rule := &domain.PriceRule{}
	if err := req.Rule.apply(rule); err != nil {
		return nil, err
	}
	if err := rule.ValidatePrices(); err != nil {
		return nil, err
	}
	return domain.CalculatePrice(basis.RuleSource(rule, item), query)
}

// priceQuery turns the rental period into rental days. The answer explains the
// counting as soon as a time or the 24 hour day makes it less than obvious.
func priceQuery(start, end string, quantity int, mode string) (domain.PriceQuery, error) {
	from, until, err := rental.ParseBounds(start, end)
	if err != nil {
		return domain.PriceQuery{}, err
	}
	query := domain.PriceQuery{Start: rental.Day(from), Days: rental.BillingDays(from, until, mode), Quantity: quantity}
	if mode == rental.BillingHours24 || !rental.Midnight(from) || !rental.Midnight(until) {
		counted := "je Kalendertag"
		if mode == rental.BillingHours24 {
			counted = "je angefangene 24 Stunden"
		}
		days := "1 Miettag"
		if query.Days != 1 {
			days = fmt.Sprintf("%d Miettage", query.Days)
		}
		query.Counted = fmt.Sprintf("%s, gezählt %s: %s", days, counted, rental.FormatPeriod(from, until))
	}
	return query, query.Validate()
}
