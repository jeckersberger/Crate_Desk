package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"sort"
	"time"
)

func ValidateFinalize(c domain.FinalizeSession) error {
	if (c.SessionType != "checkout" && c.SessionType != "checkin") || c.ProjectID == uuid.Nil || len(c.EventIDs) < 1 || len(c.EventIDs) > 1000 {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Bitte Art, Projekt und 1 bis 1000 gebuchte Scans angeben.")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range c.EventIDs {
		if id == uuid.Nil || seen[id] {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Ein Scan ist ungültig oder doppelt. Bitte neu laden.")
		}
		seen[id] = true
	}
	if c.SignatureData != nil {
		_, err := domain.ValidateSignature(*c.SignatureData)
		return err
	}
	return nil
}
func protocolHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func (r *SessionRepo) Finalize(ctx context.Context, tenant, actor, id uuid.UUID, c domain.FinalizeSession) (*domain.SessionProtocol, bool, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, false, apperrors.ErrUnauthorized
	}
	if id == uuid.Nil {
		return nil, false, apperrors.ErrBadRequest
	}
	if err := ValidateFinalize(c); err != nil {
		return nil, false, err
	}
	raw, _ := json.Marshal(struct {
		Actor, Session uuid.UUID
		Command        domain.FinalizeSession
	}{actor, id, c})
	hash := protocolHash(raw)
	var result *domain.SessionProtocol
	created := false
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "session-finalize:"+id.String()); err != nil {
			return err
		}
		session, err := scanSession(tx.QueryRow(ctx, `SELECT `+sessionColumns+` FROM scan_sessions WHERE id=$1 FOR UPDATE`, id))
		var now time.Time
		if stampErr := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); stampErr != nil {
			return stampErr
		}
		now = now.UTC()
		if errors.Is(err, pgx.ErrNoRows) {
			session = &domain.ScanSession{ID: id, TenantID: tenant, SessionType: c.SessionType, ProjectID: &c.ProjectID, StartedBy: actor, StartedAt: now, Status: domain.SessionStatusActive}
			session, err = scanSession(tx.QueryRow(ctx, `INSERT INTO scan_sessions(id,tenant_id,session_type,project_id,started_by,started_at,items_count,status) VALUES($1,$2,$3,$4,$5,$6,0,'active') RETURNING `+sessionColumns, id, tenant, c.SessionType, c.ProjectID, actor, now))
		}
		if err != nil {
			return err
		}
		if session.TenantID != tenant {
			return apperrors.ErrNotFound
		}
		if session.StartedBy != actor {
			return apperrors.ErrForbidden
		}
		var savedHash *string
		var saved []byte
		if err = tx.QueryRow(ctx, `SELECT protocol_command_hash,protocol_snapshot FROM scan_sessions WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&savedHash, &saved); err != nil {
			return err
		}
		if savedHash != nil {
			if *savedHash != hash {
				return apperrors.Wrap(apperrors.ErrConflict, "Dieses Protokoll wurde bereits mit anderen Angaben abgeschlossen. Bitte neu laden.")
			}
			return json.Unmarshal(saved, &result)
		}
		if session.SessionType != c.SessionType || (session.ProjectID != nil && *session.ProjectID != c.ProjectID) {
			return apperrors.Wrap(apperrors.ErrConflict, "Art oder Projekt passt nicht zum begonnenen Protokoll. Bitte neu laden.")
		}
		if session.Status != "active" && session.Status != "completed" {
			return apperrors.ErrConflict
		}
		signature := session.SignatureData
		if c.SignatureData != nil {
			if signature != "" && signature != *c.SignatureData {
				return apperrors.Wrap(apperrors.ErrConflict, "Die gespeicherte Unterschrift kann nicht mehr geändert werden.")
			}
			signature = *c.SignatureData
		}
		var signatureHash *string
		if signature != "" {
			value, err := domain.ValidateSignature(signature)
			if err != nil {
				return apperrors.Wrap(apperrors.ErrConflict, "Die gespeicherte Unterschrift ist nicht lesbar. Bitte ein neues Protokoll beginnen.")
			}
			signatureHash = &value
		}
		ids := append([]uuid.UUID{}, c.EventIDs...)
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
		events := []*domain.ScanEvent{}
		var quantity int64
		for _, eventID := range ids {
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
			if event.Action != c.SessionType || event.ProjectID == nil || *event.ProjectID != c.ProjectID || event.EquipmentID == nil || *event.EquipmentID == uuid.Nil || event.StockRevision <= 0 || event.Quantity <= 0 || (event.SessionID != nil && *event.SessionID != id) {
				return apperrors.Wrap(apperrors.ErrConflict, "Ein Scan passt nicht zu Art oder Projekt dieses Protokolls. Bitte neu laden.")
			}
			var owner uuid.UUID
			err = tx.QueryRow(ctx, `SELECT session_id FROM scan_session_events WHERE tenant_id=$1 AND event_id=$2`, tenant, eventID).Scan(&owner)
			if err == nil {
				return apperrors.Wrap(apperrors.ErrConflict, "Ein Scan gehört bereits zu einem abgeschlossenen Protokoll. Bitte neu laden.")
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			quantity += int64(event.Quantity)
			if quantity > 2147483647 {
				return apperrors.Wrap(apperrors.ErrBadRequest, "Die Menge ist zu groß. Bitte die Menge prüfen.")
			}
			events = append(events, event)
		}
		if err = completeCaseGroups(ctx, tx, tenant, events, ids); err != nil {
			return err
		}
		for _, event := range events {
			if _, err = tx.Exec(ctx, `INSERT INTO scan_session_events(tenant_id,session_id,event_id) VALUES($1,$2,$3)`, tenant, id, event.ID); err != nil {
				return err
			}
		}
		// Update the session and freeze the database-normalized representation. Old
		// completion timestamps survive one-time repair of unfinalized sessions.
		session, err = scanSession(tx.QueryRow(ctx, `UPDATE scan_sessions SET project_id=$3,signature_data=$4,items_count=$5,status='completed',ended_at=COALESCE(ended_at,$6) WHERE tenant_id=$1 AND id=$2 RETURNING `+sessionColumns, tenant, id, c.ProjectID, signature, quantity, now))
		if err != nil {
			return err
		}
		// Lock in global UUID order, but preserve the approved request order in
		// the frozen evidence manifest and every subsequent receipt.
		positions := map[uuid.UUID]int{}
		for i, eventID := range c.EventIDs {
			positions[eventID] = i
		}
		sort.Slice(events, func(i, j int) bool { return positions[events[i].ID] < positions[events[j].ID] })
		manifest, err := json.Marshal(struct {
			Session         *domain.ScanSession `json:"session"`
			Events          []*domain.ScanEvent `json:"events"`
			FinalizedAt     time.Time           `json:"finalized_at"`
			SignatureSHA256 *string             `json:"signature_sha256"`
		}{session, events, now, signatureHash})
		if err != nil {
			return err
		}
		manifestText := string(manifest)
		digest := protocolHash(manifest)
		result = &domain.SessionProtocol{Session: session, Events: events, FinalizedAt: &now, SHA256: &digest, SignatureSHA256: signatureHash, ManifestJSON: &manifestText, Photos: []domain.Photo{}}
		snapshot, _ := json.Marshal(result)
		if _, err = tx.Exec(ctx, `UPDATE scan_sessions SET finalized_at=$3,protocol_sha256=$4,protocol_command_hash=$5,protocol_snapshot=$6 WHERE tenant_id=$1 AND id=$2`, tenant, id, now, digest, hash, snapshot); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return result, created, nil
}
