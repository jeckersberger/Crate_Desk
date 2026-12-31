package httphandler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// PricingHandler handles pricing HTTP endpoints.
type PricingHandler struct {
	pricingService *application.PricingService
	logger         zerolog.Logger
}

// NewPricingHandler creates a new PricingHandler.
func NewPricingHandler(pricingService *application.PricingService, logger zerolog.Logger) *PricingHandler {
	return &PricingHandler{
		pricingService: pricingService,
		logger:         logger.With().Str("handler", "pricing").Logger(),
	}
}

// priceFactors is the body of GET and PUT /price-rules/factors.
type priceFactors struct {
	Factors []domain.DurationTier `json:"factors"`
}

func decodePricing(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return errors.Wrap(errors.ErrBadRequest, "Die Preisangaben sind ungültig. Bitte die Eingaben prüfen.")
	}
	return nil
}

// answer runs a pricing request for the signed-in user and writes the result.
func (h *PricingHandler) answer(w http.ResponseWriter, r *http.Request, run func(*middleware.Claims) (any, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	result, err := run(claims)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, result)
}

func (h *PricingHandler) fail(w http.ResponseWriter, err error) {
	h.logger.Debug().Err(err).Msg("pricing request failed")
	errors.HandleError(w, err)
}

// CalculatePrice calculates the rental price for a specific equipment item.
func (h *PricingHandler) CalculatePrice(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		id, err := parseUUID(chi.URLParam(r, "id"))
		if err != nil {
			return nil, err
		}
		var req application.PriceCalculationRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body")
		}
		req.EquipmentID = id
		return h.pricingService.Calculate(r.Context(), claims.TenantID, req)
	})
}

// CalculateBatch prices all lines of a document.
func (h *PricingHandler) CalculateBatch(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		var req application.PriceBatchRequest
		if err := decodePricing(r, &req); err != nil {
			return nil, err
		}
		return h.pricingService.CalculateBatch(r.Context(), claims.TenantID, r.Header.Get("Authorization"), req)
	})
}

// Preview calculates with unsaved rules or factors.
func (h *PricingHandler) Preview(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		var req application.PricePreviewRequest
		if err := decodePricing(r, &req); err != nil {
			return nil, err
		}
		return h.pricingService.Preview(r.Context(), claims.TenantID, req)
	})
}

// GetFactors returns the company-wide duration factors.
func (h *PricingHandler) GetFactors(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		factors, err := h.pricingService.Factors(r.Context(), claims.TenantID)
		return priceFactors{factors}, err
	})
}

// PutFactors replaces the company-wide duration factors.
func (h *PricingHandler) PutFactors(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		var req priceFactors
		if err := decodePricing(r, &req); err != nil {
			return nil, err
		}
		if req.Factors == nil {
			return nil, errors.Wrap(errors.ErrBadRequest, "Die Tabelle mit den Mietfaktoren fehlt.")
		}
		factors, err := h.pricingService.SaveFactors(r.Context(), claims.TenantID, claims.UserID, req.Factors)
		return priceFactors{factors}, err
	})
}

// priceSettings is the body of GET and PUT /price-rules/settings.
type priceSettings struct {
	BillingDay string `json:"billing_day"`
}

// GetSettings returns how the company counts rental days.
func (h *PricingHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		mode, err := h.pricingService.BillingDay(r.Context(), claims.TenantID)
		return priceSettings{mode}, err
	})
}

// PutSettings changes how the company counts rental days.
func (h *PricingHandler) PutSettings(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		var req priceSettings
		if err := decodePricing(r, &req); err != nil {
			return nil, err
		}
		return req, h.pricingService.SaveBillingDay(r.Context(), claims.TenantID, claims.UserID, req.BillingDay)
	})
}

// ListPriceRules returns the price rules, optionally of one device or category.
func (h *PricingHandler) ListPriceRules(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	p := pagination.Parse(r)
	filter := domain.PriceRuleFilter{Page: p.Page, PerPage: p.PerPage}
	for name, target := range map[string]**uuid.UUID{"equipment_id": &filter.EquipmentID, "category_id": &filter.CategoryID} {
		if value := r.URL.Query().Get(name); value != "" {
			id, err := parseUUID(value)
			if err != nil {
				errors.HandleError(w, err)
				return
			}
			*target = &id
		}
	}
	rules, total, err := h.pricingService.ListPriceRules(r.Context(), claims.TenantID, filter)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.SuccessWithMeta(w, rules, response.Meta{Page: p.Page, PerPage: p.PerPage, Total: total})
}

// CreatePriceRule creates a new price rule.
func (h *PricingHandler) CreatePriceRule(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	var input application.PriceRuleInput
	if err := decodePricing(r, &input); err != nil {
		h.fail(w, err)
		return
	}
	rule, err := h.pricingService.CreatePriceRule(r.Context(), claims.TenantID, input)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Created(w, rule)
}

// UpdatePriceRule changes the given fields of a price rule.
func (h *PricingHandler) UpdatePriceRule(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, func(claims *middleware.Claims) (any, error) {
		id, err := parseUUID(chi.URLParam(r, "id"))
		if err != nil {
			return nil, err
		}
		return h.pricingService.UpdatePriceRule(r.Context(), id, claims.TenantID, func(input *application.PriceRuleInput) error {
			return decodePricing(r, input)
		})
	})
}

// DeletePriceRule removes a price rule.
func (h *PricingHandler) DeletePriceRule(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err == nil {
		err = h.pricingService.DeletePriceRule(r.Context(), id, claims.TenantID)
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	response.NoContent(w)
}
