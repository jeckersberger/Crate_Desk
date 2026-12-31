package httphandler_test

import (
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"time"
)

func (m *mockProjectRepo) RequireReservationHistoryPreserved(context.Context, uuid.UUID, uuid.UUID) error {
	return nil
}
func (m *mockReservationRepo) FindOperation(_ context.Context, tenant, op uuid.UUID) (*domain.ReservationOperation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.operations[tenant.String()+op.String()], nil
}
func (m *mockReservationRepo) PrepareOperation(_ context.Context, tenant uuid.UUID, op *domain.ReservationOperation) (*domain.ReservationOperation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.operations == nil {
		m.operations = make(map[string]*domain.ReservationOperation)
	}
	key := tenant.String() + op.Command.OperationID.String()
	if prior := m.operations[key]; prior != nil {
		if prior.RequestHash != op.RequestHash {
			return nil, apperrors.ErrConflict
		}
		return prior, nil
	}
	copy := *op
	m.operations[key] = &copy
	return &copy, nil
}
func (m *mockReservationRepo) SaveProjection(_ context.Context, r *domain.Reservation, _ *rental.RequirementResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveErr != nil {
		return m.saveErr
	}
	if prior := m.reservations[r.ID]; prior != nil && prior.RentalRevision > r.RentalRevision {
		return apperrors.ErrConflict
	}
	copy := *r
	m.reservations[r.ID] = &copy
	return nil
}
func (m *mockRentalCore) ListRequirements(_ context.Context, auth string, project, equipment *uuid.UUID) ([]rental.Requirement, error) {
	m.auth = auth
	m.reads++
	if m.err != nil {
		return nil, m.err
	}
	rows := make([]rental.Requirement, 0)
	for _, r := range m.requirements {
		if project != nil && r.ProjectID != *project || equipment != nil && r.EquipmentID != *equipment {
			continue
		}
		rows = append(rows, r)
	}
	return rows, nil
}
func (m *mockRentalCore) ExecuteRequirement(_ context.Context, auth string, c rental.RequirementCommand) (*rental.RequirementResult, error) {
	m.auth = auth
	m.requirementCommands = append(m.requirementCommands, c)
	if m.err != nil {
		return nil, m.err
	}
	if m.requirements == nil {
		m.requirements = make(map[uuid.UUID]rental.Requirement)
		m.requirementResults = make(map[uuid.UUID]*rental.RequirementResult)
	}
	if prior := m.requirementResults[c.OperationID]; prior != nil {
		if m.requirements[c.RequirementID].Revision != prior.Requirement.Revision {
			return nil, apperrors.ErrConflict
		}
		return prior, nil
	}
	if m.requirements[c.RequirementID].Revision != c.ExpectedRevision {
		return nil, apperrors.ErrConflict
	}
	r := rental.Requirement{ID: c.RequirementID, ProjectID: c.ProjectID, EquipmentID: c.EquipmentID, Kind: c.Kind, Quantity: c.Quantity, StartsAt: c.StartsAt, EndsAt: c.EndsAt, Status: c.Status, Revision: c.ExpectedRevision + 1}
	if c.Status == rental.RequirementConfirmed {
		id := uuid.New()
		r.AllocationID = &id
	}
	result := &rental.RequirementResult{OperationID: c.OperationID, Requirement: r, AcceptedAt: time.Now()}
	m.requirements[r.ID] = r
	m.requirementResults[c.OperationID] = result
	return result, nil
}
