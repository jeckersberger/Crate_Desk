package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

// CreateBundleRequest holds the data needed to create a new equipment bundle.
type CreateBundleRequest struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	CategoryID  *uuid.UUID `json:"category_id,omitempty"`
	IsActive    *bool      `json:"is_active,omitempty"`

	ShopVisible     *bool   `json:"shop_visible,omitempty"`
	ShopDescription *string `json:"shop_description,omitempty"`
}

// UpdateBundleRequest holds optional fields for patching a bundle.
type UpdateBundleRequest struct {
	Name        *string    `json:"name,omitempty"`
	Description *string    `json:"description,omitempty"`
	CategoryID  *uuid.UUID `json:"category_id,omitempty"`
	IsActive    *bool      `json:"is_active,omitempty"`

	ShopVisible     *bool   `json:"shop_visible,omitempty"`
	ShopDescription *string `json:"shop_description,omitempty"`
}

// AddBundleItemRequest holds the data needed to add an equipment type to a bundle.
type AddBundleItemRequest struct {
	EquipmentTypeID uuid.UUID `json:"equipment_type_id"`
	Quantity        int       `json:"quantity"`
	IsOptional      bool      `json:"is_optional"`
	Notes           string    `json:"notes,omitempty"`
	SortOrder       int       `json:"sort_order"`
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// BundleService implements the application-level use cases for equipment bundles.
type BundleService struct {
	bundleRepo domain.BundleRepository
	logger     zerolog.Logger
}

// NewBundleService constructs a new BundleService.
func NewBundleService(
	bundleRepo domain.BundleRepository,
	logger zerolog.Logger,
) *BundleService {
	return &BundleService{
		bundleRepo: bundleRepo,
		logger:     logger.With().Str("service", "bundle").Logger(),
	}
}

// Create validates the request and persists a new bundle.
func (s *BundleService) Create(
	ctx context.Context,
	tenantID uuid.UUID,
	req CreateBundleRequest,
) (*domain.Bundle, error) {
	if req.Name == "" {
		return nil, fmt.Errorf("bundle name is required")
	}

	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	now := time.Now()
	bundle := &domain.Bundle{
		ID:          uuid.New(),
		TenantID:    tenantID,
		Name:        req.Name,
		Description: req.Description,
		CategoryID:  req.CategoryID,
		IsActive:    isActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := applyShopFields(bundle, req.ShopVisible, req.ShopDescription); err != nil {
		return nil, err
	}

	if err := s.bundleRepo.Create(ctx, bundle); err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to create bundle")
		return nil, fmt.Errorf("create bundle: %w", err)
	}

	s.logger.Info().
		Str("bundle_id", bundle.ID.String()).
		Str("tenant_id", tenantID.String()).
		Msg("bundle created")

	return bundle, nil
}

// GetByID retrieves a single bundle by ID within a tenant scope (includes items).
func (s *BundleService) GetByID(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) (*domain.Bundle, error) {
	b, err := s.bundleRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("bundle_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to get bundle by id")
		return nil, fmt.Errorf("get bundle by id: %w", err)
	}
	return b, nil
}

// List returns all bundles for a tenant.
func (s *BundleService) List(
	ctx context.Context,
	tenantID uuid.UUID,
) ([]*domain.Bundle, error) {
	items, err := s.bundleRepo.List(ctx, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to list bundles")
		return nil, fmt.Errorf("list bundles: %w", err)
	}
	return items, nil
}

// Update patches an existing bundle with non-nil fields from the request.
func (s *BundleService) Update(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
	req UpdateBundleRequest,
) (*domain.Bundle, error) {
	existing, err := s.bundleRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("bundle_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to fetch bundle for update")
		return nil, fmt.Errorf("update bundle – fetch: %w", err)
	}

	if req.Name != nil {
		if *req.Name == "" {
			return nil, fmt.Errorf("bundle name must not be empty")
		}
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.CategoryID != nil {
		existing.CategoryID = req.CategoryID
	}
	if req.IsActive != nil {
		existing.IsActive = *req.IsActive
	}

	if err := applyShopFields(existing, req.ShopVisible, req.ShopDescription); err != nil {
		return nil, err
	}

	existing.UpdatedAt = time.Now()

	if err := s.bundleRepo.Update(ctx, existing); err != nil {
		s.logger.Error().Err(err).
			Str("bundle_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to update bundle")
		return nil, fmt.Errorf("update bundle: %w", err)
	}

	s.logger.Info().
		Str("bundle_id", id.String()).
		Str("tenant_id", tenantID.String()).
		Msg("bundle updated")

	return existing, nil
}

func applyShopFields(bundle *domain.Bundle, visible *bool, description *string) error {
	if visible != nil {
		bundle.ShopVisible = *visible
	}
	if description != nil {
		bundle.ShopDescription = strings.TrimSpace(*description)
	}
	return domain.ValidateShopText(bundle.ShopDescription)
}

// Delete removes a bundle by ID.
func (s *BundleService) Delete(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) error {
	if err := s.bundleRepo.Delete(ctx, id, tenantID); err != nil {
		s.logger.Error().Err(err).
			Str("bundle_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to delete bundle")
		return fmt.Errorf("delete bundle: %w", err)
	}

	s.logger.Info().
		Str("bundle_id", id.String()).
		Str("tenant_id", tenantID.String()).
		Msg("bundle deleted")

	return nil
}

// AddItem adds an equipment type to a bundle.
func (s *BundleService) AddItem(
	ctx context.Context,
	tenantID uuid.UUID,
	bundleID uuid.UUID,
	req AddBundleItemRequest,
) (*domain.BundleItem, error) {
	if req.Quantity < 1 {
		return nil, fmt.Errorf("quantity must be at least 1")
	}

	// Verify the bundle exists and belongs to the tenant.
	if _, err := s.bundleRepo.GetByID(ctx, bundleID, tenantID); err != nil {
		s.logger.Error().Err(err).
			Str("bundle_id", bundleID.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to verify bundle for add item")
		return nil, fmt.Errorf("add item – verify bundle: %w", err)
	}

	item := &domain.BundleItem{
		ID:              uuid.New(),
		BundleID:        bundleID,
		EquipmentTypeID: req.EquipmentTypeID,
		Quantity:        req.Quantity,
		IsOptional:      req.IsOptional,
		Notes:           req.Notes,
		SortOrder:       req.SortOrder,
	}

	if err := s.bundleRepo.AddItem(ctx, item); err != nil {
		s.logger.Error().Err(err).
			Str("bundle_id", bundleID.String()).
			Str("equipment_type_id", req.EquipmentTypeID.String()).
			Msg("failed to add item to bundle")
		return nil, fmt.Errorf("add item to bundle: %w", err)
	}

	s.logger.Info().
		Str("bundle_id", bundleID.String()).
		Str("equipment_type_id", req.EquipmentTypeID.String()).
		Int("quantity", req.Quantity).
		Msg("item added to bundle")

	return item, nil
}

// RemoveItem removes an equipment type from a bundle by item ID.
func (s *BundleService) RemoveItem(
	ctx context.Context,
	tenantID uuid.UUID,
	itemID uuid.UUID,
	bundleID uuid.UUID,
) error {
	if err := s.bundleRepo.RemoveItem(ctx, itemID, tenantID, bundleID); err != nil {
		s.logger.Error().Err(err).
			Str("item_id", itemID.String()).
			Str("bundle_id", bundleID.String()).
			Msg("failed to remove item from bundle")
		return fmt.Errorf("remove item from bundle: %w", err)
	}

	s.logger.Info().
		Str("item_id", itemID.String()).
		Str("bundle_id", bundleID.String()).
		Msg("item removed from bundle")

	return nil
}
