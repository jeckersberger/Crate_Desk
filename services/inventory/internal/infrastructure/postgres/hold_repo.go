package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const holdColumns = `equipment_id,reference_id,source,quantity,reason,released_at IS NULL,created_by,created_at,updated_by,updated_at,released_by,released_at`

func scanHold(row pgx.Row) (h domain.EquipmentHold, err error) {
	err = row.Scan(&h.EquipmentID, &h.ReferenceID, &h.Source, &h.Quantity, &h.Reason, &h.Active, &h.CreatedBy, &h.CreatedAt, &h.UpdatedBy, &h.UpdatedAt, &h.ReleasedBy, &h.ReleasedAt)
	return
}

func activeHolds(ctx context.Context, db database.DBTX, tenant uuid.UUID, equipment ...uuid.UUID) (map[uuid.UUID][]domain.EquipmentHold, error) {
	result := map[uuid.UUID][]domain.EquipmentHold{}
	if len(equipment) == 0 {
		return result, nil
	}
	rows, err := db.Query(ctx, `SELECT `+holdColumns+` FROM equipment_holds WHERE tenant_id=$1 AND equipment_id=ANY($2) AND released_at IS NULL ORDER BY created_at,reference_id`, tenant, equipment)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		h, err := scanHold(rows)
		if err != nil {
			return nil, err
		}
		result[h.EquipmentID] = append(result[h.EquipmentID], h)
	}
	return result, rows.Err()
}

// heldStock is what holds take away from a stock row the caller has locked.
type heldStock struct {
	quantity int64
	holds    []domain.EquipmentHold
}

func loadHeldStock(ctx context.Context, db database.DBTX, tenant, equipment uuid.UUID, total, blocked int64) (heldStock, error) {
	holds, err := activeHolds(ctx, db, tenant, equipment)
	if err != nil {
		return heldStock{}, err
	}
	return heldStock{domain.HeldQuantity(holds[equipment], total, blocked), holds[equipment]}, nil
}

func (h heldStock) conflict() error {
	var s rental.StockSnapshot
	h.apply(&s)
	return heldConflict(s)
}

func heldConflict(s rental.StockSnapshot) error {
	labels := []string{}
	for _, hold := range s.Holds {
		labels = append(labels, hold.Reason)
	}
	return conflict(fmt.Sprintf("Nicht genügend verleihbarer Bestand: %d Stück gesperrt (%s)", s.QuantityHeld, strings.Join(labels, "; ")))
}

// explain names the holds when they take part in a rejected stock request.
func (h heldStock) explain(err error) error {
	var app *apperrors.AppError
	if h.quantity > 0 && errors.As(err, &app) && app.HTTPStatus == 409 {
		return h.conflict()
	}
	return err
}

func (h heldStock) apply(s *rental.StockSnapshot) {
	s.QuantityHeld = h.quantity
	// Without holds the list stays nil, so a stored receipt reads back unchanged.
	s.Holds = nil
	for _, hold := range h.holds {
		s.Holds = append(s.Holds, rental.StockHold{ReferenceID: hold.ReferenceID, Source: hold.Source, Quantity: int64(hold.Quantity), Reason: hold.Label()})
	}
}

// attachHolds completes equipment read from the database.
func (r *EquipmentRepo) attachHolds(ctx context.Context, tenant uuid.UUID, items ...*domain.Equipment) error {
	ids := make([]uuid.UUID, 0, len(items))
	for _, e := range items {
		ids = append(ids, e.ID)
	}
	holds, err := activeHolds(ctx, r.pool, tenant, ids...)
	if err != nil {
		return fmt.Errorf("equipment_repo: holds: %w", err)
	}
	for _, e := range items {
		e.Holds = append([]domain.EquipmentHold{}, holds[e.ID]...)
		e.QuantityHeld = int(domain.HeldQuantity(e.Holds, int64(e.QuantityTotal), int64(e.QuantityBlocked)))
	}
	return nil
}

func (r *EquipmentRepo) withHolds(ctx context.Context, tenant uuid.UUID, e *domain.Equipment) (*domain.Equipment, error) {
	if err := r.attachHolds(ctx, tenant, e); err != nil {
		return nil, err
	}
	return e, nil
}

// Holds lists the active holds of one item, optionally with the released ones.
func (r *RentalRepo) Holds(ctx context.Context, tenant, equipment uuid.UUID, released bool) ([]domain.EquipmentHold, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	var found bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2)`, tenant, equipment).Scan(&found); err != nil {
		return nil, err
	}
	if !found {
		return nil, apperrors.ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT `+holdColumns+` FROM equipment_holds WHERE tenant_id=$1 AND equipment_id=$2 AND (released_at IS NULL OR $3) ORDER BY released_at DESC NULLS FIRST,created_at,reference_id LIMIT 200`, tenant, equipment, released)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.EquipmentHold{}
	for rows.Next() {
		h, err := scanHold(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, h)
	}
	return result, rows.Err()
}

// HoldHistory lists every change of all holds of one item, newest first.
func (r *RentalRepo) HoldHistory(ctx context.Context, tenant, equipment uuid.UUID, page, perPage int) ([]domain.HoldEvent, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	const where = ` FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND action IN ('hold.set','hold.released')`
	var found bool
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2),(SELECT COUNT(*)`+where+`)`, tenant, equipment).Scan(&found, &total); err != nil {
		return nil, 0, err
	}
	if !found {
		return nil, 0, apperrors.ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT id,action,user_id,created_at,details`+where+` ORDER BY created_at DESC,id LIMIT $3 OFFSET $4`, tenant, equipment, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []domain.HoldEvent{}
	for rows.Next() {
		var event domain.HoldEvent
		var details []byte
		if err = rows.Scan(&event.ID, &event.Action, &event.ActorID, &event.CreatedAt, &details); err != nil {
			return nil, 0, err
		}
		if err = json.Unmarshal(details, &event.Hold); err != nil {
			return nil, 0, err
		}
		result = append(result, event)
	}
	return result, total, rows.Err()
}

// lockHold serialises holds with every stock movement through the equipment row.
func lockHold(ctx context.Context, tx pgx.Tx, tenant, equipment, reference uuid.UUID) (total int, current *domain.EquipmentHold, err error) {
	err = tx.QueryRow(ctx, `SELECT COALESCE(quantity_total,0) FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, equipment).Scan(&total)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, apperrors.ErrNotFound
	}
	if err != nil {
		return 0, nil, err
	}
	h, err := scanHold(tx.QueryRow(ctx, `SELECT `+holdColumns+` FROM equipment_holds WHERE tenant_id=$1 AND equipment_id=$2 AND reference_id=$3`, tenant, equipment, reference))
	if errors.Is(err, pgx.ErrNoRows) {
		return total, nil, nil
	}
	return total, &h, err
}

func recordHold(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID, action string, h domain.EquipmentHold) error {
	details, err := json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, h.EquipmentID, action, actor, details)
	return err
}

// SetHold brings the hold of a reference into the wanted state. Accepted
// reservations stay; they show up as a stock conflict and as a shortage.
func (r *RentalRepo) SetHold(ctx context.Context, tenant, actor, equipment, reference uuid.UUID, wanted domain.HoldRequest) (*domain.EquipmentHold, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if equipment == uuid.Nil || reference == uuid.Nil || !wanted.Valid() {
		return nil, badCommand("Sperre braucht eine Quelle (echeck oder repair), eine positive Menge und einen Grund mit höchstens 2000 Zeichen")
	}
	wanted.Reason = strings.TrimSpace(wanted.Reason)
	var result domain.EquipmentHold
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		total, current, err := lockHold(ctx, tx, tenant, equipment, reference)
		if err != nil {
			return err
		}
		quantity := max(total, 1)
		if wanted.Quantity != nil {
			if *wanted.Quantity > quantity {
				return badCommand(fmt.Sprintf("Sperrmenge muss zwischen 1 und dem Bestand von %d liegen", quantity))
			}
			quantity = *wanted.Quantity
		}
		if current != nil {
			if current.Source != wanted.Source {
				return conflict("Dieser Vorgang hat bereits eine Sperre aus einer anderen Quelle")
			}
			if current.Active && current.Quantity == quantity && current.Reason == wanted.Reason {
				result = *current
				return nil
			}
		}
		// A reopened reference starts a new hold; the history keeps the earlier one.
		result, err = scanHold(tx.QueryRow(ctx, `INSERT INTO equipment_holds AS h(tenant_id,equipment_id,reference_id,source,quantity,reason,created_by,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7,$7)
			ON CONFLICT(tenant_id,equipment_id,reference_id) DO UPDATE SET quantity=EXCLUDED.quantity,reason=EXCLUDED.reason,updated_by=EXCLUDED.updated_by,updated_at=NOW(),
			created_by=CASE WHEN h.released_at IS NULL THEN h.created_by ELSE EXCLUDED.created_by END,created_at=CASE WHEN h.released_at IS NULL THEN h.created_at ELSE NOW() END,released_by=NULL,released_at=NULL
			RETURNING `+holdColumns, tenant, equipment, reference, wanted.Source, quantity, wanted.Reason, actor))
		if err != nil {
			return err
		}
		return recordHold(ctx, tx, tenant, actor, "hold.set", result)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// ReleaseHold is idempotent: an unknown or released reference is not held.
func (r *RentalRepo) ReleaseHold(ctx context.Context, tenant, actor, equipment, reference uuid.UUID) (*domain.EquipmentHold, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	result := domain.EquipmentHold{EquipmentID: equipment, ReferenceID: reference}
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		_, current, err := lockHold(ctx, tx, tenant, equipment, reference)
		if err != nil || current == nil {
			return err
		}
		if !current.Active {
			result = *current
			return nil
		}
		result, err = scanHold(tx.QueryRow(ctx, `UPDATE equipment_holds SET released_by=$4,released_at=NOW(),updated_by=$4,updated_at=NOW() WHERE tenant_id=$1 AND equipment_id=$2 AND reference_id=$3 RETURNING `+holdColumns, tenant, equipment, reference, actor))
		if err != nil {
			return err
		}
		return recordHold(ctx, tx, tenant, actor, "hold.released", result)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
