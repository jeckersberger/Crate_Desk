package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"time"
)

type PhotoRepo struct{ pool *pgxpool.Pool }

func NewPhotoRepo(pool *pgxpool.Pool) *PhotoRepo { return &PhotoRepo{pool: pool} }
func (r *PhotoRepo) Put(ctx context.Context, tenant, actor, eventID, id uuid.UUID, picture domain.PhotoImage) (*domain.Photo, bool, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, false, apperrors.ErrUnauthorized
	}
	if eventID == uuid.Nil || id == uuid.Nil || len(picture.Bytes) < 1 || len(picture.Bytes) > domain.PhotoMaxBytes {
		return nil, false, apperrors.ErrBadRequest
	}
	var result *domain.Photo
	created := false
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		// Stable global photo identity precedes the event lock. Different photo IDs
		// on the same event serialize on its row before evaluating the five limit.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "return-photo:"+id.String()); err != nil {
			return err
		}
		var raw, storedBytes []byte
		var storedTenant uuid.UUID
		err := tx.QueryRow(ctx, `SELECT tenant_id,metadata,original_bytes FROM return_photos WHERE id=$1`, id).Scan(&storedTenant, &raw, &storedBytes)
		if err == nil {
			if storedTenant != tenant {
				return apperrors.ErrNotFound
			}
			var saved domain.Photo
			if err = json.Unmarshal(raw, &saved); err != nil {
				return err
			}
			if saved.UploadedBy != actor {
				return apperrors.ErrForbidden
			}
			if saved.EventID != eventID || !bytes.Equal(storedBytes, picture.Bytes) || saved.ContentType != picture.ContentType {
				return apperrors.Wrap(apperrors.ErrConflict, "Dieses Foto wurde bereits mit anderen Angaben gespeichert. Bitte neu aufnehmen.")
			}
			result = &saved
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		event, err := scanScanEvent(tx.QueryRow(ctx, `SELECT `+scanEventColumns+` FROM scan_events WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, eventID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return err
		}
		if event.UserID != actor {
			return apperrors.ErrForbidden
		}
		if !event.AcceptsPhotos() {
			return apperrors.Wrap(apperrors.ErrConflict, "Fotos sind nur zu einer gebuchten Ausgabe oder Rückgabe möglich. Bitte zuerst buchen.")
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM return_photos WHERE tenant_id=$1 AND event_id=$2`, tenant, eventID).Scan(&count); err != nil {
			return err
		}
		if count >= domain.PhotoMaxPerEvent {
			return apperrors.Wrap(apperrors.ErrConflict, "Zu jeder Buchung sind höchstens fünf Fotos möglich.")
		}
		var now time.Time
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return err
		}
		digest := sha256.Sum256(picture.Bytes)
		result = &domain.Photo{ID: id, EventID: eventID, TenantID: tenant, EquipmentID: *event.EquipmentID, ProjectID: *event.ProjectID, SessionID: event.SessionID, UploadedBy: actor, SHA256: hex.EncodeToString(digest[:]), ContentType: picture.ContentType, ByteSize: len(picture.Bytes), Width: picture.Width, Height: picture.Height, CreatedAt: now.UTC(), OccurredAt: event.Timestamp, ConditionRating: event.ConditionRating, ConditionNotes: event.ConditionNotes, Disposition: event.Disposition, Quantity: event.Quantity, AllocationID: event.AllocationID, Action: event.Action}
		raw, err = json.Marshal(result)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO return_photos(id,tenant_id,event_id,equipment_id,project_id,metadata,original_bytes,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, tenant, eventID, result.EquipmentID, result.ProjectID, raw, picture.Bytes, result.CreatedAt)
		if err == nil {
			created = true
		}
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return result, created, nil
}
func (r *PhotoRepo) ListEvent(ctx context.Context, tenant, event uuid.UUID) ([]domain.Photo, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if event == uuid.Nil {
		return nil, apperrors.ErrBadRequest
	}
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM scan_events WHERE tenant_id=$1 AND id=$2)`, tenant, event).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, apperrors.ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT metadata FROM return_photos WHERE tenant_id=$1 AND event_id=$2 ORDER BY created_at,id`, tenant, event)
	if err != nil {
		return nil, err
	}
	return photoRows(rows)
}
func (r *PhotoRepo) List(ctx context.Context, tenant uuid.UUID, f domain.PhotoFilter) ([]domain.Photo, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	if (f.EquipmentID == nil && f.ProjectID == nil) || (f.EquipmentID != nil && *f.EquipmentID == uuid.Nil) || (f.ProjectID != nil && *f.ProjectID == uuid.Nil) || f.Page < 1 || f.Page > 1000000 || f.PerPage < 1 || f.PerPage > 100 {
		return nil, 0, apperrors.ErrBadRequest
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)
	var total int64
	where := ` WHERE tenant_id=$1 AND ($2::uuid IS NULL OR equipment_id=$2) AND ($3::uuid IS NULL OR project_id=$3)`
	if err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM return_photos`+where, tenant, f.EquipmentID, f.ProjectID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, `SELECT metadata FROM return_photos`+where+` ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5`, tenant, f.EquipmentID, f.ProjectID, f.PerPage, (f.Page-1)*f.PerPage)
	if err != nil {
		return nil, 0, err
	}
	result, err := photoRows(rows)
	if err != nil {
		return nil, 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	return result, total, nil
}
func photoRows(rows pgx.Rows) ([]domain.Photo, error) {
	defer rows.Close()
	result := []domain.Photo{}
	for rows.Next() {
		var raw []byte
		var photo domain.Photo
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &photo); err != nil {
			return nil, err
		}
		result = append(result, photo)
	}
	return result, rows.Err()
}
func (r *PhotoRepo) Content(ctx context.Context, tenant, event, id uuid.UUID) (*domain.Photo, []byte, error) {
	if tenant == uuid.Nil {
		return nil, nil, apperrors.ErrUnauthorized
	}
	if event == uuid.Nil || id == uuid.Nil {
		return nil, nil, apperrors.ErrBadRequest
	}
	var raw, content []byte
	err := r.pool.QueryRow(ctx, `SELECT metadata,original_bytes FROM return_photos WHERE tenant_id=$1 AND event_id=$2 AND id=$3`, tenant, event, id).Scan(&raw, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var photo domain.Photo
	if err = json.Unmarshal(raw, &photo); err != nil {
		return nil, nil, err
	}
	return &photo, content, nil
}

var _ domain.PhotoRepository = (*PhotoRepo)(nil)
