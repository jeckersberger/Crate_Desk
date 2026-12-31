package application

import (
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type PackingCore interface {
	ExecutePackingLifecycle(context.Context, string, rental.PackingLifecycleCommand) (*rental.PackingLifecycleResult, error)
	ExecutePacking(context.Context, string, rental.PackingCommand) (*rental.PackingResult, error)
	ListPacking(context.Context, string, uuid.UUID, uuid.UUID) ([]rental.PackingLine, error)
	Execute(context.Context, string, rental.Command) (*rental.Result, error)
	ListProject(context.Context, string, uuid.UUID) ([]rental.Allocation, error)
}

func packingUnavailable() error {
	return apperrors.New("PACKING_UNAVAILABLE", "Packlistenabgleich ist momentan nicht verfügbar", 503)
}
func packingItem(line rental.PackingLine) *domain.PacklistItem {
	a := line.Allocation
	status := "planned"
	switch {
	case line.Status == "removed":
		status = "removed"
	case a.Status == "released":
		status = "cancelled"
	case a.CheckedOut == a.Quantity && a.Quantity > 0 && a.Outstanding == 0:
		status = "returned"
	case a.Returned+a.ReturnedDamaged > a.Consumed: // used-up material did not come back
		status = "partial_return"
	case a.CheckedOut > 0:
		status = "loaded"
	case line.QuantityPacked >= a.Quantity && a.Quantity > 0:
		status = "packed"
	case line.QuantityPacked > 0:
		status = "packing"
	}
	return &domain.PacklistItem{ID: line.ID, PacklistID: line.PacklistID, EquipmentID: line.EquipmentID, AllocationID: &line.AllocationID, PackingRevision: line.Revision, QuantityPlanned: a.Quantity, QuantityPacked: line.QuantityPacked, QuantityCheckedOut: a.CheckedOut, QuantityReturned: a.Returned, QuantityDamaged: a.ReturnedDamaged, QuantityConsumed: a.Consumed, Outstanding: a.Outstanding, SourceKind: a.SourceKind, Status: status, Damaged: a.ReturnedDamaged > 0}
}
func (s *PacklistService) PackingItems(ctx context.Context, auth string, tenant, packlist uuid.UUID) ([]*domain.PacklistItem, error) {
	header, err := s.packlistRepo.GetByID(ctx, packlist, tenant)
	if err != nil {
		return nil, err
	}
	if _, err := s.projectRepo.GetByID(ctx, header.ProjectID, tenant); err != nil {
		return nil, err
	}
	if s.core == nil {
		return nil, packingUnavailable()
	}
	lines, err := s.core.ListPacking(ctx, auth, header.ProjectID, packlist)
	if err != nil {
		return nil, err
	}
	local, err := s.packlistRepo.GetItems(ctx, packlist, tenant)
	if err != nil {
		return nil, err
	}
	indexed := make(map[uuid.UUID]rental.PackingLine)
	items := make([]*domain.PacklistItem, 0)
	for _, line := range lines {
		if line.PacklistID != packlist || line.ProjectID != header.ProjectID {
			return nil, apperrors.New("PACKING_INVALID_RESPONSE", "Ungültige Packlistenzuordnung", 502)
		}
		indexed[line.ID] = line
		if line.Status != "removed" {
			items = append(items, packingItem(line))
		}
	}
	for _, item := range local {
		if _, ok := indexed[item.ID]; ok {
			continue
		}
		if item.AllocationID != nil {
			return nil, apperrors.New("PACKING_INCONSISTENT", "Packlistenposition konnte nicht abgeglichen werden", 503)
		}
		copy := *item
		copy.ReconciliationRequired = true
		items = append(items, &copy)
	}
	return items, nil
}
func (s *PacklistService) PackingSummary(ctx context.Context, auth string, tenant, packlist uuid.UUID) (*domain.PacklistSummary, error) {
	items, err := s.PackingItems(ctx, auth, tenant, packlist)
	if err != nil {
		return nil, err
	}
	summary := &domain.PacklistSummary{Total: len(items)}
	for _, item := range items {
		switch item.Status {
		case "planned", "packing":
			summary.Planned++
		case "packed":
			summary.Packed++
		case "loaded", "partial_return":
			summary.Loaded++
		case "returned":
			summary.Returned++
		}
		if item.QuantityDamaged > 0 || item.Damaged {
			summary.Damaged++
		}
	}
	return summary, nil
}

// ValidatePackingMembers rejects legacy mutations only after parent/tenant
// membership is established, without exposing another packlist's item IDs.
func (s *PacklistService) ValidatePackingMembers(ctx context.Context, tenant, packlist uuid.UUID, ids []uuid.UUID) error {
	header, err := s.packlistRepo.GetByID(ctx, packlist, tenant)
	if err != nil {
		return err
	}
	if _, err := s.projectRepo.GetByID(ctx, header.ProjectID, tenant); err != nil {
		return err
	}
	for _, id := range ids {
		item, err := s.packlistRepo.GetItemByID(ctx, id, tenant)
		if err != nil {
			return err
		}
		if item.PacklistID != packlist {
			return apperrors.ErrNotFound
		}
	}
	return apperrors.Wrap(apperrors.ErrConflict, "Bitte die Packmenge mit Revision ändern oder eine ausdrückliche Ausgabe/Rücknahme buchen; alte Status- und Rückgabefelder buchen keinen Bestand")
}
