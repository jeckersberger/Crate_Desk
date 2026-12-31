package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const stockMovementActions = `action IN ('rental.checkout','rental.checkin','stock.move_stock','warehouse.receive_stock','warehouse.block_stock','stock.reconcile_stock','stock.release_repaired','stock.count_completed','stock.transfer_dispatched','stock.transfer_received','stock.transfer_returned','stock.transfer_loss')`

type movementQuantities struct {
	Available *int64 `json:"quantity_available"`
	Total     *int64 `json:"quantity_total"`
}

// movementDetails reads the shared parts of the differently shaped audit records.
type movementDetails struct {
	Quantity       *int64              `json:"quantity"`
	FromLocationID *uuid.UUID          `json:"from_location_id"`
	ToLocationID   *uuid.UUID          `json:"to_location_id"`
	LocationID     *uuid.UUID          `json:"location_id"`
	SourceLocation *uuid.UUID          `json:"source_location_id"`
	ProjectID      *uuid.UUID          `json:"project_id"`
	Disposition    string              `json:"disposition"`
	Reason         string              `json:"reason"`
	Notes          string              `json:"notes"`
	Reference      string              `json:"reference"`
	Before         *movementQuantities `json:"before"`
	After          *movementQuantities `json:"after"`
}

type movementRecord struct {
	movementDetails
	Command     *movementDetails `json:"command"`
	Result      *movementDetails `json:"result"`
	StockResult *movementDetails `json:"stock_result"`
}

// StockMovements returns one page of everything that changed an article's stock.
func (r *RentalRepo) StockMovements(ctx context.Context, tenant, equipment uuid.UUID, page, perPage int) ([]domain.StockMovement, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	if equipment == uuid.Nil || page < 1 || page > 1000000 || perPage < 1 || perPage > 100 {
		return nil, 0, badCommand("Das Gerät oder die Seitenangabe ist ungültig. Bitte neu laden.")
	}
	var exists bool
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2),(SELECT COUNT(*) FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND `+stockMovementActions+`)`, tenant, equipment).Scan(&exists, &total); err != nil {
		return nil, 0, err
	}
	if !exists {
		return nil, 0, apperrors.ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT id,action,created_at,user_id,details FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND `+stockMovementActions+` ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4`, tenant, equipment, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, err
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.StockMovement, error) {
		var id uuid.UUID
		var action string
		var at time.Time
		var actor *uuid.UUID
		var raw []byte
		if err := row.Scan(&id, &action, &at, &actor, &raw); err != nil {
			return domain.StockMovement{}, err
		}
		return stockMovement(id, action, at, actor, raw)
	})
	if err != nil {
		return nil, 0, err
	}
	return result, total, r.nameMovementPlaces(ctx, tenant, result)
}

func stockMovement(id uuid.UUID, action string, at time.Time, actor *uuid.UUID, raw []byte) (domain.StockMovement, error) {
	m := domain.StockMovement{ID: id, Action: action[strings.Index(action, ".")+1:], At: at, ActorID: actor}
	var record movementRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return m, err
	}
	for _, d := range []*movementDetails{&record.movementDetails, record.Command, record.StockResult, record.Result} {
		if d == nil {
			continue
		}
		m.Quantity = firstSet(m.Quantity, d.Quantity)
		m.ProjectID = firstSet(m.ProjectID, d.ProjectID)
		m.FromLocationID = firstSet(m.FromLocationID, d.FromLocationID)
		m.ToLocationID = firstSet(m.ToLocationID, d.ToLocationID)
		m.Disposition = firstText(m.Disposition, d.Disposition)
		m.Reason = firstText(m.Reason, d.Notes, d.Reason)
		m.Reference = firstText(m.Reference, d.Reference)
		if d.Before != nil && d.After != nil && m.AvailableBefore == nil {
			m.AvailableBefore, m.AvailableAfter = d.Before.Available, d.After.Available
			m.TotalBefore, m.TotalAfter = d.Before.Total, d.After.Total
		}
		switch m.Action {
		case "receive_stock":
			m.ToLocationID = firstSet(m.ToLocationID, d.LocationID)
		case "block_stock":
			m.FromLocationID = firstSet(m.FromLocationID, d.LocationID)
		case "release_repaired":
			m.FromLocationID = firstSet(m.FromLocationID, d.SourceLocation)
		}
	}
	return m, nil
}

func (r *RentalRepo) nameMovementPlaces(ctx context.Context, tenant uuid.UUID, movements []domain.StockMovement) error {
	ids := []uuid.UUID{}
	for _, m := range movements {
		for _, id := range []*uuid.UUID{m.FromLocationID, m.ToLocationID} {
			if id != nil {
				ids = append(ids, *id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.pool.Query(ctx, `SELECT location_id,btrim(warehouse_name||' '||code) FROM stock_places WHERE tenant_id=$1 AND location_id=ANY($2)`, tenant, ids)
	if err != nil {
		return err
	}
	names := map[uuid.UUID]string{}
	var id uuid.UUID
	var name string
	if _, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return err
	}
	for i := range movements {
		if m := &movements[i]; m.FromLocationID != nil {
			m.FromPlace = names[*m.FromLocationID]
		}
		if m := &movements[i]; m.ToLocationID != nil {
			m.ToPlace = names[*m.ToLocationID]
		}
	}
	return nil
}

func firstSet[T any](values ...*T) *T {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func firstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
