package application

import (
	"bytes"
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"mime"
)

type PhotoService struct{ repo domain.PhotoRepository }

func NewPhotoService(repo domain.PhotoRepository) *PhotoService { return &PhotoService{repo: repo} }
func ValidatePhotoImage(raw []byte, contentType string) (domain.PhotoImage, error) {
	result := domain.PhotoImage{}
	media, params, err := mime.ParseMediaType(contentType)
	if err != nil || len(params) > 0 || (media != "image/jpeg" && media != "image/png") || len(raw) == 0 || len(raw) > domain.PhotoMaxBytes {
		return result, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte ein Foto im Format JPEG oder PNG mit höchstens 3 MB verwenden.")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || int64(config.Width)*int64(config.Height) > 16000000 || "image/"+format != media {
		return result, apperrors.Wrap(apperrors.ErrBadRequest, "Das Bildformat ist ungültig oder das Foto ist zu groß (höchstens 4096 Pixel je Seite und 16 Megapixel).")
	}
	decoded, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil || "image/"+format != media || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return result, apperrors.Wrap(apperrors.ErrBadRequest, "Das Foto ist beschädigt. Bitte erneut aufnehmen.")
	}
	return domain.PhotoImage{Bytes: raw, ContentType: media, Width: config.Width, Height: config.Height}, nil
}
func (s *PhotoService) Put(ctx context.Context, tenant, actor, event, id uuid.UUID, raw []byte, contentType string) (*domain.Photo, bool, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, false, apperrors.ErrUnauthorized
	}
	if event == uuid.Nil || id == uuid.Nil {
		return nil, false, apperrors.ErrBadRequest
	}
	picture, err := ValidatePhotoImage(raw, contentType)
	if err != nil {
		return nil, false, err
	}
	return s.repo.Put(ctx, tenant, actor, event, id, picture)
}
func (s *PhotoService) ListEvent(ctx context.Context, tenant, event uuid.UUID) ([]domain.Photo, error) {
	return s.repo.ListEvent(ctx, tenant, event)
}
func (s *PhotoService) List(ctx context.Context, tenant uuid.UUID, filter domain.PhotoFilter) ([]domain.Photo, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	if (filter.EquipmentID == nil && filter.ProjectID == nil) || filter.Page < 1 || filter.Page > 1000000 || filter.PerPage < 1 || filter.PerPage > 100 {
		return nil, 0, apperrors.ErrBadRequest
	}
	return s.repo.List(ctx, tenant, filter)
}
func (s *PhotoService) Content(ctx context.Context, tenant, event, id uuid.UUID) (*domain.Photo, []byte, error) {
	return s.repo.Content(ctx, tenant, event, id)
}
