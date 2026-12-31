package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

func (r *SessionRepo) Protocol(ctx context.Context, tenant, id uuid.UUID) (*domain.SessionProtocol, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if id == uuid.Nil {
		return nil, apperrors.ErrBadRequest
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT protocol_snapshot FROM scan_sessions WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	result := &domain.SessionProtocol{Events: []*domain.ScanEvent{}, Photos: []domain.Photo{}}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, result); err != nil {
			return nil, err
		}
	} else {
		result.Session, err = scanSession(tx.QueryRow(ctx, `SELECT `+sessionColumns+` FROM scan_sessions WHERE tenant_id=$1 AND id=$2`, tenant, id))
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT `+scanEventColumns+` FROM scan_events WHERE tenant_id=$1 AND session_id=$2 ORDER BY timestamp,id`, tenant, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			event, err := scanScanEvent(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			result.Events = append(result.Events, event)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	ids := []uuid.UUID{}
	for _, event := range result.Events {
		ids = append(ids, event.ID)
	}
	rows, err := tx.Query(ctx, `SELECT metadata FROM return_photos WHERE tenant_id=$1 AND event_id=ANY($2::uuid[]) ORDER BY created_at,id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	result.Photos, err = photoRows(rows)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}
func (r *SessionRepo) ListSessions(ctx context.Context, tenant uuid.UUID, f domain.SessionFilter) ([]domain.SessionSummary, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	if f.ProjectID == uuid.Nil || (f.SessionType != "" && f.SessionType != "checkout" && f.SessionType != "checkin") || f.Page < 1 || f.Page > 1000000 || f.PerPage < 1 || f.PerPage > 100 {
		return nil, 0, apperrors.ErrBadRequest
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)
	var total int64
	if err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM scan_sessions WHERE tenant_id=$1 AND project_id=$2 AND ($3='' OR session_type=$3)`, tenant, f.ProjectID, f.SessionType).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, `SELECT jsonb_build_object('id',s.id,'tenant_id',s.tenant_id,'session_type',s.session_type,'project_id',s.project_id,'started_by',s.started_by,'started_at',s.started_at,'ended_at',s.ended_at,'items_count',s.items_count,'status',s.status,'finalized_at',s.finalized_at,'sha256',s.protocol_sha256,'has_signature',COALESCE(s.signature_data,'')<>'','event_count',
 (SELECT COUNT(*) FROM scan_events e WHERE e.tenant_id=s.tenant_id AND ((s.finalized_at IS NULL AND e.session_id=s.id) OR (s.finalized_at IS NOT NULL AND EXISTS(SELECT 1 FROM scan_session_events a WHERE a.tenant_id=s.tenant_id AND a.session_id=s.id AND a.event_id=e.id)))),
 'photo_count',(SELECT COUNT(*) FROM return_photos p WHERE p.tenant_id=s.tenant_id AND ((s.finalized_at IS NULL AND EXISTS(SELECT 1 FROM scan_events e WHERE e.tenant_id=s.tenant_id AND e.session_id=s.id AND e.id=p.event_id)) OR (s.finalized_at IS NOT NULL AND EXISTS(SELECT 1 FROM scan_session_events a WHERE a.tenant_id=s.tenant_id AND a.session_id=s.id AND a.event_id=p.event_id)))))
 FROM scan_sessions s WHERE s.tenant_id=$1 AND s.project_id=$2 AND ($3='' OR s.session_type=$3) ORDER BY s.started_at DESC,s.id DESC LIMIT $4 OFFSET $5`, tenant, f.ProjectID, f.SessionType, f.PerPage, (f.Page-1)*f.PerPage)
	if err != nil {
		return nil, 0, err
	}
	result := []domain.SessionSummary{}
	for rows.Next() {
		var raw []byte
		var summary domain.SessionSummary
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, 0, err
		}
		if err = json.Unmarshal(raw, &summary); err != nil {
			rows.Close()
			return nil, 0, err
		}
		result = append(result, summary)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	return result, total, nil
}

var _ domain.ProtocolRepository = (*SessionRepo)(nil)
