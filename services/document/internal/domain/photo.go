package domain

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const (
	// MaxPhotoSize limits the uploaded file; what is stored is much smaller.
	MaxPhotoSize = 20 << 20
	// MaxPhotosPerReference keeps galleries and backups manageable.
	MaxPhotosPerReference = 20

	ReferenceEquipment     = "equipment"
	ReferenceEquipmentType = "equipment_type"
)

var (
	ErrPhotoEmpty     = apperrors.New("PHOTO_EMPTY", "Bitte ein Foto auswählen", http.StatusBadRequest)
	ErrPhotoTooLarge  = apperrors.New("PHOTO_TOO_LARGE", "Das Foto ist größer als 20 MB", http.StatusRequestEntityTooLarge)
	ErrPhotoType      = apperrors.New("PHOTO_TYPE", "Bitte ein Foto im Format JPEG, PNG oder WebP auswählen", http.StatusUnsupportedMediaType)
	ErrPhotoDamaged   = apperrors.New("PHOTO_DAMAGED", "Das Foto ist beschädigt oder animiert und kann nicht gelesen werden", http.StatusBadRequest)
	ErrPhotoPixels    = apperrors.New("PHOTO_PIXELS", "Das Foto hat zu viele Bildpunkte. Bitte verkleinern oder als normales JPEG speichern.", http.StatusBadRequest)
	ErrPhotoTooSmall  = apperrors.New("PHOTO_TOO_SMALL", "Das Foto ist zu klein. Es muss mindestens 32 x 32 Bildpunkte haben.", http.StatusBadRequest)
	ErrPhotoLimit     = apperrors.New("PHOTO_LIMIT", "Es sind höchstens 20 Fotos möglich. Bitte zuerst eines löschen.", http.StatusConflict)
	ErrPhotoReference = apperrors.New("PHOTO_REFERENCE", "Fotos sind nur an Geräten und Gerätetypen möglich", http.StatusBadRequest)
	ErrPhotoOrder     = apperrors.New("PHOTO_ORDER", "Die Fotos wurden inzwischen geändert. Bitte die Ansicht neu laden.", http.StatusConflict)
)

// PhotoReference names the equipment or equipment type a photo belongs to.
type PhotoReference struct {
	ReferenceType string    `json:"reference_type"`
	ReferenceID   uuid.UUID `json:"reference_id"`
}

// Valid reports whether photos may be attached to the reference.
func (r PhotoReference) Valid() bool {
	return r.ReferenceID != uuid.Nil && (r.ReferenceType == ReferenceEquipment || r.ReferenceType == ReferenceEquipmentType)
}

// Photo describes one stored picture; the bytes are read separately.
type Photo struct {
	ID       uuid.UUID `json:"id"`
	TenantID uuid.UUID `json:"tenant_id"`
	PhotoReference
	Position    int        `json:"position"`
	ShopVisible bool       `json:"shop_visible"`
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	UploadedBy  *uuid.UUID `json:"uploaded_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// PhotoCover is the title picture of one reference.
type PhotoCover struct {
	PhotoReference
	PhotoID uuid.UUID `json:"photo_id"`
}

// ShopPhoto is a picture that was released for the web shop.
type ShopPhoto struct {
	PhotoReference
	ID     uuid.UUID `json:"id"`
	Width  int       `json:"width"`
	Height int       `json:"height"`
}

// PhotoImages holds the two stored versions, both JPEG.
type PhotoImages struct {
	Large, Thumbnail []byte
	Width, Height    int
}

// PhotoRepository persists photos, always within one tenant.
type PhotoRepository interface {
	// Create appends the photo behind the existing ones and sets its position.
	Create(ctx context.Context, photo *Photo, images PhotoImages) error
	List(ctx context.Context, tenantID uuid.UUID, ref PhotoReference) ([]Photo, error)
	Covers(ctx context.Context, tenantID uuid.UUID, equipment, types []uuid.UUID) ([]PhotoCover, error)
	Image(ctx context.Context, tenantID, id uuid.UUID, thumbnail bool) ([]byte, error)
	// ShopPhotos and ShopImage know only pictures released for the web shop.
	ShopPhotos(ctx context.Context, tenantID uuid.UUID, equipment, types []uuid.UUID) ([]ShopPhoto, error)
	ShopImage(ctx context.Context, tenantID, id uuid.UUID, thumbnail bool) ([]byte, error)
	// Reorder needs exactly the stored photos, otherwise it changes nothing.
	Reorder(ctx context.Context, tenantID uuid.UUID, ref PhotoReference, ids []uuid.UUID) ([]Photo, error)
	SetShopVisible(ctx context.Context, tenantID, id uuid.UUID, visible bool) (*Photo, error)
	Delete(ctx context.Context, tenantID, id uuid.UUID) error
}
