package application

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type PackingChange struct {
	OperationID      uuid.UUID `json:"operation_id"`
	AllocationID     uuid.UUID `json:"allocation_id"`
	QuantityPacked   int       `json:"quantity_packed"`
	ExpectedRevision *int64    `json:"expected_revision"`
}
type PackingMovement struct {
	OperationID      uuid.UUID  `json:"operation_id"`
	Action           string     `json:"action"`
	Quantity         int        `json:"quantity"`
	Disposition      string     `json:"disposition,omitempty"`
	Notes            string     `json:"notes,omitempty"`
	LocationID       *uuid.UUID `json:"location_id,omitempty"`
	SourceUnassigned bool       `json:"source_unassigned,omitempty"`
}
type PackingMovementResult struct {
	FromLocationID *uuid.UUID           `json:"from_location_id"`
	ToLocationID   *uuid.UUID           `json:"to_location_id"`
	StockRevision  int64                `json:"stock_revision"`
	OperationID    uuid.UUID            `json:"operation_id"`
	Action         string               `json:"action"`
	Quantity       int                  `json:"quantity"`
	Disposition    string               `json:"disposition,omitempty"`
	Item           *domain.PacklistItem `json:"item"`
}

func (s *PacklistService) packingLine(ctx context.Context, auth string, header *domain.Packlist, item uuid.UUID) (*rental.PackingLine, error) {
	lines, err := s.core.ListPacking(ctx, auth, header.ProjectID, header.ID)
	if err != nil {
		return nil, err
	}
	for _, line := range lines {
		if line.ID == item {
			if line.PacklistID != header.ID || line.ProjectID != header.ProjectID {
				return nil, apperrors.ErrNotFound
			}
			copy := line
			return &copy, nil
		}
	}
	return nil, apperrors.ErrNotFound
}
func (s *PacklistService) ChangePacking(ctx context.Context, auth string, tenant, packlist, item uuid.UUID, action string, req PackingChange) (*domain.PacklistItem, error) {
	if req.OperationID == uuid.Nil {
		return nil, apperrors.ErrBadRequest
	}
	if action == "bind" {
		item = uuid.NewSHA1(tenant, []byte("packitem:"+req.OperationID.String()))
	}
	if action == "bind" || action == "reconcile" {
		if req.AllocationID == uuid.Nil {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte eine bestehende Materialzuweisung über allocation_id auswählen")
		}
	}
	if action == "set_packed" || action == "unbind" {
		if req.ExpectedRevision == nil || *req.ExpectedRevision < 1 || req.QuantityPacked < 0 {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Gültige expected_revision und nicht negative Packmenge erforderlich")
		}
	}
	header, err := s.packlistRepo.GetByID(ctx, packlist, tenant)
	if err != nil {
		return nil, err
	}
	if s.core == nil {
		return nil, packingUnavailable()
	}
	hash := packingHash(action, packlist, item, req)
	var result *domain.PacklistItem
	err = s.packingLock(ctx, tenant, header.ProjectID, func(txctx context.Context, journal domain.PackingJournal, p *domain.Project) error {
		fresh, err := s.packlistRepo.GetByID(txctx, packlist, tenant)
		if err != nil {
			return err
		}
		op, err := journal.FindPackingOperation(txctx, tenant, req.OperationID)
		if err != nil {
			return err
		}
		if op != nil && op.RequestHash != hash {
			return apperrors.ErrConflict
		}
		if op == nil {
			if fresh.Status == "complete" {
				return apperrors.Wrap(apperrors.ErrConflict, "Packliste zuerst wieder auf Entwurf oder Packen setzen")
			}
			if terminalPackingProject(p) {
				return apperrors.Wrap(apperrors.ErrConflict, "Projekt zuerst wieder öffnen")
			}
			prepared := &domain.PackingOperation{OperationID: req.OperationID, ProjectID: p.ID, PacklistID: packlist, ItemID: item, Action: action, RequestHash: hash}
			command := rental.PackingCommand{OperationID: req.OperationID, ProjectID: p.ID, PacklistID: packlist, ItemID: item, Action: action, AllocationID: req.AllocationID, QuantityPacked: req.QuantityPacked}
			if action == "bind" || action == "reconcile" {
				command.Action = rental.BindPacking
				allocations, err := s.core.ListProject(txctx, auth, p.ID)
				if err != nil {
					return err
				}
				var allocation *rental.Allocation
				for _, a := range allocations {
					if a.ID == req.AllocationID && a.ProjectID == p.ID {
						copy := a
						allocation = &copy
					}
				}
				if allocation == nil {
					return apperrors.ErrNotFound
				}
				command.QuantityPacked = 0
				if action == "reconcile" {
					original, err := s.packlistRepo.GetItemByID(txctx, item, tenant)
					if err != nil {
						return err
					}
					if original.PacklistID != packlist {
						return apperrors.ErrNotFound
					}
					if original.AllocationID != nil || original.EquipmentID != allocation.EquipmentID {
						return apperrors.Wrap(apperrors.ErrConflict, "Alte Position und ausgewählte Zuweisung stimmen nicht überein oder sind bereits abgeglichen")
					}
					prepared.Original = original
				}
			} else {
				line, err := s.packingLine(txctx, auth, fresh, item)
				if err != nil {
					return err
				}
				if line.Status == "removed" {
					return apperrors.ErrConflict
				}
				command.AllocationID = line.AllocationID
				command.ExpectedRevision = *req.ExpectedRevision
			}
			prepared.Packing = &command
			op, err = journal.PreparePackingOperation(txctx, tenant, prepared)
			if err != nil {
				return err
			}
		}
		if op.Packing == nil {
			return apperrors.ErrConflict
		}
		accepted, err := s.core.ExecutePacking(txctx, auth, *op.Packing)
		if err != nil {
			return err
		}
		if accepted == nil || accepted.OperationID != req.OperationID || accepted.Packing.ID != item || accepted.Packing.PacklistID != packlist {
			return apperrors.New("PACKING_INVALID_RESPONSE", "Ungültige Packbestätigung", 502)
		}
		result = packingItem(accepted.Packing)
		result.OperationID = &req.OperationID
		if err := journal.SavePackingItem(txctx, tenant, p.ID, result); err != nil {
			return err
		}
		raw, _ := json.Marshal(accepted)
		return journal.FinishPackingOperation(txctx, tenant, req.OperationID, raw)
	})
	return result, err
}

func (s *PacklistService) MovePacking(ctx context.Context, auth string, tenant, packlist, item uuid.UUID, req PackingMovement) (*PackingMovementResult, error) {
	if req.OperationID == uuid.Nil || req.Quantity <= 0 || int64(req.Quantity) > 2147483647 || (req.Action != rental.Checkout && req.Action != rental.Checkin) {
		return nil, apperrors.ErrBadRequest
	}
	if (req.LocationID != nil && *req.LocationID == uuid.Nil) || (req.SourceUnassigned && (req.Action != rental.Checkout || req.LocationID != nil)) {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Ungültige Ortsauswahl: source_unassigned ist nur für eine Ausgabe ohne location_id zulässig")
	}
	if req.Action == rental.Checkin && req.Disposition == "" {
		req.Disposition = rental.Serviceable
	}
	if (req.Action == rental.Checkin && req.Disposition != rental.Serviceable && req.Disposition != rental.Damaged) || (req.Action == rental.Checkout && req.Disposition != "") {
		return nil, apperrors.ErrBadRequest
	}
	header, err := s.packlistRepo.GetByID(ctx, packlist, tenant)
	if err != nil {
		return nil, err
	}
	if s.core == nil {
		return nil, packingUnavailable()
	}
	hash := packingHash("movement", packlist, item, req)
	var result *PackingMovementResult
	err = s.packingLock(ctx, tenant, header.ProjectID, func(txctx context.Context, journal domain.PackingJournal, p *domain.Project) error {
		fresh, err := s.packlistRepo.GetByID(txctx, packlist, tenant)
		if err != nil {
			return err
		}
		op, err := journal.FindPackingOperation(txctx, tenant, req.OperationID)
		if err != nil {
			return err
		}
		if op != nil && op.RequestHash != hash {
			return apperrors.ErrConflict
		}
		if op == nil {
			if fresh.Status == "complete" {
				return apperrors.Wrap(apperrors.ErrConflict, "Packliste zuerst wieder auf Entwurf oder Packen setzen")
			}
			if terminalPackingProject(p) {
				return apperrors.Wrap(apperrors.ErrConflict, "Projekt zuerst wieder öffnen")
			}
			line, err := s.packingLine(txctx, auth, fresh, item)
			if err != nil {
				return err
			}
			if line.Status != "active" {
				return apperrors.ErrConflict
			}
			command := &rental.Command{OperationID: req.OperationID, Action: req.Action, ProjectID: &p.ID, EquipmentID: line.EquipmentID, AllocationID: &line.AllocationID, Quantity: req.Quantity, Disposition: req.Disposition, Notes: req.Notes, LocationID: req.LocationID, SourceUnassigned: req.SourceUnassigned}
			op, err = journal.PreparePackingOperation(txctx, tenant, &domain.PackingOperation{OperationID: req.OperationID, ProjectID: p.ID, PacklistID: packlist, ItemID: item, Action: "movement", RequestHash: hash, Movement: command})
			if err != nil {
				return err
			}
		}
		if op.Movement == nil {
			return apperrors.ErrConflict
		}
		accepted, err := s.core.Execute(txctx, auth, *op.Movement)
		if err != nil {
			return err
		}
		if accepted == nil || accepted.OperationID != req.OperationID || accepted.Allocation.ID != *op.Movement.AllocationID {
			return apperrors.New("PACKING_INVALID_RESPONSE", "Ungültige Bewegungsbestätigung", 502)
		}
		line, err := s.packingLine(txctx, auth, fresh, item)
		if err != nil {
			return err
		}
		if line.AllocationID != *op.Movement.AllocationID {
			return apperrors.ErrConflict
		}
		current := packingItem(*line)
		current.OperationID = &req.OperationID
		if err := journal.SavePackingItem(txctx, tenant, p.ID, current); err != nil {
			return err
		}
		result = &PackingMovementResult{OperationID: req.OperationID, Action: op.Movement.Action, Quantity: op.Movement.Quantity, Disposition: op.Movement.Disposition, Item: current, FromLocationID: accepted.FromLocationID, ToLocationID: accepted.ToLocationID, StockRevision: accepted.StockRevision}
		raw, _ := json.Marshal(accepted)
		return journal.FinishPackingOperation(txctx, tenant, req.OperationID, raw)
	})
	return result, err
}
