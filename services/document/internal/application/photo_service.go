package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// PhotoService manages the photos of equipment and equipment types. Whether the
// equipment exists is known to the inventory service only, so references are
// stored as given within the tenant, like those of attachments.
type PhotoService struct {
	repo   domain.PhotoRepository
	logger zerolog.Logger
}

// NewPhotoService creates a new PhotoService.
func NewPhotoService(repo domain.PhotoRepository, logger zerolog.Logger) *PhotoService {
	return &PhotoService{repo: repo, logger: logger.With().Str("service", "photo").Logger()}
}

// Create checks, scales and stores one photo behind the existing ones.
func (s *PhotoService) Create(ctx context.Context, tenantID, userID uuid.UUID, ref domain.PhotoReference, content []byte) (*domain.Photo, error) {
	if !ref.Valid() {
		return nil, domain.ErrPhotoReference
	}
	images, err := preparePhoto(ctx, content)
	if err != nil {
		return nil, err
	}
	photo := &domain.Photo{
		ID: uuid.New(), TenantID: tenantID, PhotoReference: ref,
		Width: images.Width, Height: images.Height, UploadedBy: &userID,
	}
	if err := s.repo.Create(ctx, photo, images); err != nil {
		return nil, err
	}
	return photo, nil
}

// List returns the photos in display order; the first is the title picture.
func (s *PhotoService) List(ctx context.Context, tenantID uuid.UUID, ref domain.PhotoReference) ([]domain.Photo, error) {
	if !ref.Valid() {
		return nil, domain.ErrPhotoReference
	}
	return s.repo.List(ctx, tenantID, ref)
}

// Covers returns the title pictures of many references at once.
func (s *PhotoService) Covers(ctx context.Context, tenantID uuid.UUID, equipment, types []uuid.UUID) ([]domain.PhotoCover, error) {
	return s.repo.Covers(ctx, tenantID, equipment, types)
}

// Image returns the JPEG bytes of one version.
func (s *PhotoService) Image(ctx context.Context, tenantID, id uuid.UUID, thumbnail bool) ([]byte, error) {
	return s.repo.Image(ctx, tenantID, id, thumbnail)
}

// ShopPhotos lists the pictures released for the web shop.
func (s *PhotoService) ShopPhotos(ctx context.Context, tenantID uuid.UUID, equipment, types []uuid.UUID) ([]domain.ShopPhoto, error) {
	return s.repo.ShopPhotos(ctx, tenantID, equipment, types)
}

// ShopImage returns the bytes of a picture released for the web shop.
func (s *PhotoService) ShopImage(ctx context.Context, tenantID, id uuid.UUID, thumbnail bool) ([]byte, error) {
	return s.repo.ShopImage(ctx, tenantID, id, thumbnail)
}

// Reorder stores a new order; ids must name every stored photo exactly once.
func (s *PhotoService) Reorder(ctx context.Context, tenantID uuid.UUID, ref domain.PhotoReference, ids []uuid.UUID) ([]domain.Photo, error) {
	if !ref.Valid() {
		return nil, domain.ErrPhotoReference
	}
	return s.repo.Reorder(ctx, tenantID, ref, ids)
}

// SetShopVisible marks a photo for the web shop.
func (s *PhotoService) SetShopVisible(ctx context.Context, tenantID, id uuid.UUID, visible bool) (*domain.Photo, error) {
	return s.repo.SetShopVisible(ctx, tenantID, id, visible)
}

// Delete removes a photo for good.
func (s *PhotoService) Delete(ctx context.Context, tenantID, userID, id uuid.UUID) error {
	if err := s.repo.Delete(ctx, tenantID, id); err != nil {
		return err
	}
	s.logger.Info().Str("photo_id", id.String()).Str("tenant_id", tenantID.String()).Str("user_id", userID.String()).Msg("photo deleted")
	return nil
}
