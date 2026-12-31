package httphandler_test

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"time"
)

func (m *mockPacklistRepo) FindPackingOperation(_ context.Context, tenant, op uuid.UUID) (*domain.PackingOperation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.operations[tenant.String()+op.String()], nil
}
func (m *mockPacklistRepo) PreparePackingOperation(_ context.Context, tenant uuid.UUID, op *domain.PackingOperation) (*domain.PackingOperation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.operations == nil {
		m.operations = make(map[string]*domain.PackingOperation)
	}
	key := tenant.String() + op.OperationID.String()
	if prior := m.operations[key]; prior != nil {
		if prior.RequestHash != op.RequestHash {
			return nil, apperrors.ErrConflict
		}
		return prior, nil
	}
	raw, _ := json.Marshal(op)
	var copy domain.PackingOperation
	json.Unmarshal(raw, &copy)
	m.operations[key] = &copy
	return &copy, nil
}
func (m *mockPacklistRepo) SavePackingHeader(_ context.Context, header *domain.Packlist, create bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveErr != nil {
		return m.saveErr
	}
	if prior := m.lists[header.ID]; prior != nil {
		if create && (prior.Name != header.Name || prior.Revision != header.Revision) {
			return apperrors.ErrConflict
		}
		if !create && (prior.Revision > header.Revision || prior.Revision < header.Revision-1) {
			return apperrors.ErrConflict
		}
	}
	copy := *header
	m.lists[header.ID] = &copy
	return nil
}
func (m *mockPacklistRepo) SavePackingItem(_ context.Context, tenant, project uuid.UUID, item *domain.PacklistItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveErr != nil {
		return m.saveErr
	}
	header := m.lists[item.PacklistID]
	if header == nil || header.TenantID != tenant || header.ProjectID != project {
		return apperrors.ErrNotFound
	}
	if prior := m.items[item.ID]; prior != nil && (prior.PacklistID != item.PacklistID || prior.PackingRevision > item.PackingRevision) {
		return apperrors.ErrConflict
	}
	copy := *item
	m.items[item.ID] = &copy
	return nil
}
func (m *mockPacklistRepo) FinishPackingOperation(context.Context, uuid.UUID, uuid.UUID, json.RawMessage) error {
	return nil
}
func (m *mockRentalCore) ListPacking(_ context.Context, auth string, project, packlist uuid.UUID) ([]rental.PackingLine, error) {
	m.auth = auth
	if m.err != nil {
		return nil, m.err
	}
	result := make([]rental.PackingLine, 0)
	for _, line := range m.packingLines {
		if line.ProjectID == project && line.PacklistID == packlist {
			result = append(result, line)
		}
	}
	return result, nil
}
func (m *mockRentalCore) ExecutePacking(_ context.Context, auth string, c rental.PackingCommand) (*rental.PackingResult, error) {
	m.auth = auth
	m.packingCommands = append(m.packingCommands, c)
	if m.err != nil {
		return nil, m.err
	}
	if m.packingLines == nil {
		m.packingLines = make(map[uuid.UUID]rental.PackingLine)
		m.packingResults = make(map[uuid.UUID]*rental.PackingResult)
	}
	if prior := m.packingResults[c.OperationID]; prior != nil {
		if m.packingLines[c.ItemID].Revision != prior.Packing.Revision {
			return nil, apperrors.ErrConflict
		}
		return prior, nil
	}
	line := m.packingLines[c.ItemID]
	if line.Revision != c.ExpectedRevision {
		return nil, apperrors.ErrConflict
	}
	if c.Action == rental.BindPacking {
		if c.QuantityPacked != 0 {
			return nil, apperrors.ErrBadRequest
		}
		for _, existing := range m.packingLines {
			if existing.AllocationID == c.AllocationID && existing.Status == "active" {
				return nil, apperrors.ErrConflict
			}
		}
		var a rental.Allocation
		for _, row := range m.allocations {
			if row.ID == c.AllocationID {
				a = row
			}
		}
		if a.ID == uuid.Nil {
			return nil, apperrors.ErrNotFound
		}
		line = rental.PackingLine{ID: c.ItemID, PacklistID: c.PacklistID, ProjectID: c.ProjectID, EquipmentID: a.EquipmentID, AllocationID: a.ID, Allocation: a, QuantityPacked: a.CheckedOut, Status: "active"}
	} else if c.Action == rental.SetPacked {
		if c.QuantityPacked < line.Allocation.CheckedOut || c.QuantityPacked > line.Allocation.Quantity {
			return nil, apperrors.ErrConflict
		}
		line.QuantityPacked = c.QuantityPacked
	} else if c.Action == rental.UnbindPacking {
		if line.QuantityPacked != 0 || line.Allocation.CheckedOut != 0 {
			return nil, apperrors.ErrConflict
		}
		line.Status = "removed"
	}
	line.Revision = c.ExpectedRevision + 1
	m.packingLines[line.ID] = line
	result := &rental.PackingResult{OperationID: c.OperationID, Action: c.Action, Packing: line, AcceptedAt: time.Now()}
	m.packingResults[c.OperationID] = result
	return result, nil
}
func (m *mockRentalCore) packingMovement(c rental.Command) (*rental.Result, error) {
	if m.requireMovementSource && c.Action == rental.Checkout && c.LocationID == nil && !c.SourceUnassigned {
		return nil, apperrors.ErrConflict
	}
	if m.packingMovements == nil {
		m.packingMovements = make(map[uuid.UUID]*rental.Result)
	}
	if prior := m.packingMovements[c.OperationID]; prior != nil {
		return prior, nil
	}
	for id, line := range m.packingLines {
		if c.AllocationID != nil && line.AllocationID == *c.AllocationID {
			if c.Action == rental.Checkout {
				if line.Allocation.CheckedOut+c.Quantity > line.QuantityPacked {
					return nil, apperrors.ErrConflict
				}
				line.Allocation.CheckedOut += c.Quantity
				line.Allocation.Outstanding += c.Quantity
			} else {
				if c.Quantity > line.Allocation.Outstanding {
					return nil, apperrors.ErrConflict
				}
				line.Allocation.Outstanding -= c.Quantity
				if c.Disposition == rental.Damaged {
					line.Allocation.ReturnedDamaged += c.Quantity
				} else {
					line.Allocation.Returned += c.Quantity
				}
			}
			m.packingLines[id] = line
			result := &rental.Result{OperationID: c.OperationID, Action: c.Action, Allocation: line.Allocation, AcceptedAt: time.Now()}
			result.StockRevision = int64(len(m.packingMovements) + 1)
			if c.Action == rental.Checkout {
				result.FromLocationID = c.LocationID
			} else {
				result.ToLocationID = c.LocationID
			}
			m.packingMovements[c.OperationID] = result
			return result, nil
		}
	}
	return nil, apperrors.ErrNotFound
}

func (m *mockRentalCore) ExecutePackingLifecycle(_ context.Context, auth string, c rental.PackingLifecycleCommand) (*rental.PackingLifecycleResult, error) {
	m.auth = auth
	m.packingLifecycleCommands = append(m.packingLifecycleCommands, c)
	if m.err != nil {
		return nil, m.err
	}
	if m.packingLifecycle == nil {
		m.packingLifecycle = map[uuid.UUID]*rental.PackingLifecycleResult{}
		m.packingVersions = map[uuid.UUID]int64{}
	}
	if prior := m.packingLifecycle[c.OperationID]; prior != nil {
		if m.packingVersions[c.PacklistID] != prior.Version {
			return nil, apperrors.ErrConflict
		}
		return prior, nil
	}
	state := "open"
	if c.Action == "close_packing" {
		state = "closed"
		for _, l := range m.packingLines {
			a := l.Allocation
			if l.PacklistID == c.PacklistID && l.Status == "active" && (a.Outstanding > 0 || (a.Status != "released" && a.Quantity > a.Returned+a.ReturnedDamaged)) {
				return nil, apperrors.ErrConflict
			}
		}
	}
	m.packingVersions[c.PacklistID]++
	ack := &rental.PackingLifecycleResult{OperationID: c.OperationID, Action: c.Action, ProjectID: c.ProjectID, PacklistID: c.PacklistID, State: state, Version: m.packingVersions[c.PacklistID], AcceptedAt: time.Now()}
	m.packingLifecycle[c.OperationID] = ack
	return ack, nil
}
