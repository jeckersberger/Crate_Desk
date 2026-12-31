package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

const photoColumns = `id, tenant_id, reference_type, reference_id, position, shop_visible, width, height, uploaded_by, created_at`

// PhotoRepo implements domain.PhotoRepository using PostgreSQL.
type PhotoRepo struct{ pool *pgxpool.Pool }

// NewPhotoRepo creates a new PhotoRepo.
func NewPhotoRepo(pool *pgxpool.Pool) *PhotoRepo { return &PhotoRepo{pool: pool} }

func scanPhoto(row pgx.Row) (p domain.Photo, err error) {
	err = row.Scan(&p.ID, &p.TenantID, &p.ReferenceType, &p.ReferenceID, &p.Position, &p.ShopVisible, &p.Width, &p.Height, &p.UploadedBy, &p.CreatedAt)
	return
}

func listPhotos(ctx context.Context, db database.DBTX, tenant uuid.UUID, ref domain.PhotoReference) ([]domain.Photo, error) {
	rows, err := db.Query(ctx, `SELECT `+photoColumns+` FROM photos WHERE tenant_id=$1 AND reference_type=$2 AND reference_id=$3 ORDER BY position`, tenant, ref.ReferenceType, ref.ReferenceID)
	if err != nil {
		return nil, fmt.Errorf("photo_repo: list: %w", err)
	}
	photos, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Photo, error) { return scanPhoto(row) })
	if err != nil {
		return nil, fmt.Errorf("photo_repo: list: %w", err)
	}
	return photos, nil
}

// lockGallery serializes uploads and sorting of one reference.
func lockGallery(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ref domain.PhotoReference) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "photos:"+tenant.String()+ref.ReferenceType+ref.ReferenceID.String())
	return err
}

func (r *PhotoRepo) inGallery(ctx context.Context, tenant uuid.UUID, ref domain.PhotoReference, change func(tx pgx.Tx) error) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockGallery(ctx, tx, tenant, ref); err != nil {
			return fmt.Errorf("photo_repo: lock: %w", err)
		}
		return change(tx)
	})
}

// Create appends the photo behind the existing ones.
func (r *PhotoRepo) Create(ctx context.Context, p *domain.Photo, images domain.PhotoImages) error {
	return r.inGallery(ctx, p.TenantID, p.PhotoReference, func(tx pgx.Tx) error {
		var stored int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(position)+1, 0) FROM photos WHERE tenant_id=$1 AND reference_type=$2 AND reference_id=$3`,
			p.TenantID, p.ReferenceType, p.ReferenceID).Scan(&stored, &p.Position); err != nil {
			return fmt.Errorf("photo_repo: create: %w", err)
		}
		if stored >= domain.MaxPhotosPerReference {
			return domain.ErrPhotoLimit
		}
		if err := tx.QueryRow(ctx, `INSERT INTO photos (id, tenant_id, reference_type, reference_id, position, width, height, large, thumbnail, uploaded_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING created_at`,
			p.ID, p.TenantID, p.ReferenceType, p.ReferenceID, p.Position, p.Width, p.Height, images.Large, images.Thumbnail, p.UploadedBy).Scan(&p.CreatedAt); err != nil {
			return fmt.Errorf("photo_repo: create: %w", err)
		}
		return nil
	})
}

// List returns the photos in display order without their bytes.
func (r *PhotoRepo) List(ctx context.Context, tenant uuid.UUID, ref domain.PhotoReference) ([]domain.Photo, error) {
	return listPhotos(ctx, r.pool, tenant, ref)
}

// Covers returns the first photo of each reference that has one.
func (r *PhotoRepo) Covers(ctx context.Context, tenant uuid.UUID, equipment, types []uuid.UUID) ([]domain.PhotoCover, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (reference_type, reference_id) reference_type, reference_id, id FROM photos
		WHERE tenant_id=$1 AND ((reference_type='equipment' AND reference_id=ANY($2)) OR (reference_type='equipment_type' AND reference_id=ANY($3)))
		ORDER BY reference_type, reference_id, position`, tenant, equipment, types)
	if err != nil {
		return nil, fmt.Errorf("photo_repo: covers: %w", err)
	}
	covers, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c domain.PhotoCover, err error) {
		err = row.Scan(&c.ReferenceType, &c.ReferenceID, &c.PhotoID)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("photo_repo: covers: %w", err)
	}
	return covers, nil
}

// Image reads the bytes of one version.
func (r *PhotoRepo) Image(ctx context.Context, tenant, id uuid.UUID, thumbnail bool) ([]byte, error) {
	return r.image(ctx, tenant, id, thumbnail, false)
}

// ShopImage reads the bytes of a picture released for the web shop.
func (r *PhotoRepo) ShopImage(ctx context.Context, tenant, id uuid.UUID, thumbnail bool) ([]byte, error) {
	return r.image(ctx, tenant, id, thumbnail, true)
}

// ShopPhotos lists the released pictures of the references in display order.
func (r *PhotoRepo) ShopPhotos(ctx context.Context, tenant uuid.UUID, equipment, types []uuid.UUID) ([]domain.ShopPhoto, error) {
	rows, err := r.pool.Query(ctx, `SELECT reference_type, reference_id, id, width, height FROM photos
		WHERE tenant_id=$1 AND shop_visible AND ((reference_type='equipment' AND reference_id=ANY($2)) OR (reference_type='equipment_type' AND reference_id=ANY($3)))
		ORDER BY reference_type, reference_id, position`, tenant, equipment, types)
	if err != nil {
		return nil, fmt.Errorf("photo_repo: shop: %w", err)
	}
	photos, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p domain.ShopPhoto, err error) {
		err = row.Scan(&p.ReferenceType, &p.ReferenceID, &p.ID, &p.Width, &p.Height)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("photo_repo: shop: %w", err)
	}
	return photos, nil
}

func (r *PhotoRepo) image(ctx context.Context, tenant, id uuid.UUID, thumbnail, shop bool) ([]byte, error) {
	column := "large"
	if thumbnail {
		column = "thumbnail"
	}
	var content []byte
	err := r.pool.QueryRow(ctx, `SELECT `+column+` FROM photos WHERE tenant_id=$1 AND id=$2 AND (shop_visible OR NOT $3)`, tenant, id, shop).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("photo_repo: image: %w", err)
	}
	return content, nil
}

// Reorder stores the positions of all photos of one reference.
func (r *PhotoRepo) Reorder(ctx context.Context, tenant uuid.UUID, ref domain.PhotoReference, ids []uuid.UUID) (photos []domain.Photo, err error) {
	err = r.inGallery(ctx, tenant, ref, func(tx pgx.Tx) error {
		stored, err := listPhotos(ctx, tx, tenant, ref)
		if err != nil {
			return err
		}
		open := make(map[uuid.UUID]bool, len(stored))
		for _, p := range stored {
			open[p.ID] = true
		}
		for _, id := range ids {
			if !open[id] {
				return domain.ErrPhotoOrder
			}
			delete(open, id)
		}
		if len(open) > 0 {
			return domain.ErrPhotoOrder
		}
		if _, err := tx.Exec(ctx, `UPDATE photos p SET position=o.position-1 FROM unnest($2::uuid[]) WITH ORDINALITY AS o(id, position) WHERE p.tenant_id=$1 AND p.id=o.id`, tenant, ids); err != nil {
			return fmt.Errorf("photo_repo: reorder: %w", err)
		}
		photos, err = listPhotos(ctx, tx, tenant, ref)
		return err
	})
	return
}

// SetShopVisible changes the web shop flag of one photo.
func (r *PhotoRepo) SetShopVisible(ctx context.Context, tenant, id uuid.UUID, visible bool) (*domain.Photo, error) {
	p, err := scanPhoto(r.pool.QueryRow(ctx, `UPDATE photos SET shop_visible=$3 WHERE tenant_id=$1 AND id=$2 RETURNING `+photoColumns, tenant, id, visible))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("photo_repo: shop_visible: %w", err)
	}
	return &p, nil
}

// Delete removes one photo.
func (r *PhotoRepo) Delete(ctx context.Context, tenant, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM photos WHERE tenant_id=$1 AND id=$2`, tenant, id)
	if err != nil {
		return fmt.Errorf("photo_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

var _ domain.PhotoRepository = (*PhotoRepo)(nil)
