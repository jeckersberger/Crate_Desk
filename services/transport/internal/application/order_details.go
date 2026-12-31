package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// ItemInput holds the data of a load position; weight and volume are per piece.
type ItemInput struct {
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name,omitempty"`
	Quantity      int       `json:"quantity,omitempty"`
	WeightKg      *float64  `json:"weight_kg,omitempty"`
	VolumeM3      *float64  `json:"volume_m3,omitempty"`
	Notes         string    `json:"notes,omitempty"`
}

// CostInput holds the data needed to add a cost entry to a tour.
type CostInput struct {
	CostType    string `json:"cost_type"`
	AmountCents int64  `json:"amount_cents"`
	Notes       string `json:"notes,omitempty"`
}

// NoteInput holds a free text entry for the tour log.
type NoteInput struct {
	Note string `json:"note"`
}

// ImportInput lists the positions to take over, for example from a packing list.
type ImportInput struct {
	Items []ItemInput `json:"items"`
}

// ImportResult tells which positions were added, which were already loaded and
// which quantities other tours of the project already carry.
type ImportResult struct {
	Added     []*domain.TransportItem `json:"added"`
	Existing  []*domain.TransportItem `json:"existing"`
	Elsewhere []ElsewhereItem         `json:"elsewhere"`
}

// ElsewhereItem is a wanted position that other tours of the same project and
// direction carry completely or in part.
type ElsewhereItem struct {
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name"`
	Wanted        int       `json:"wanted"`
	Loaded        int       `json:"loaded"`
	Remaining     int       `json:"remaining"`
}

func (in ItemInput) newItem(orderID, tenantID uuid.UUID) (*domain.TransportItem, error) {
	item := &domain.TransportItem{
		ID: uuid.New(), TenantID: tenantID, OrderID: orderID, EquipmentID: in.EquipmentID,
		EquipmentName: strings.TrimSpace(in.EquipmentName), Quantity: in.Quantity,
		WeightKg: in.WeightKg, VolumeM3: in.VolumeM3, Notes: strings.TrimSpace(in.Notes),
	}
	if item.Quantity == 0 {
		item.Quantity = 1
	}
	return item, item.Validate()
}

// AddItem adds an equipment item to a tour that has not departed yet.
func (s *OrderService) AddItem(ctx context.Context, orderID, tenantID uuid.UUID, in ItemInput) (*domain.TransportItem, error) {
	item, err := in.newItem(orderID, tenantID)
	if err != nil {
		return nil, err
	}
	err = s.changeLoad(ctx, orderID, tenantID, func(ctx context.Context, _ *domain.TransportOrder, items []*domain.TransportItem) error {
		for _, existing := range items {
			if existing.EquipmentID == item.EquipmentID {
				return domain.ErrDuplicateItem
			}
		}
		return s.Items.Create(ctx, item)
	})
	if err != nil {
		return nil, fmt.Errorf("add item: %w", err)
	}
	return item, nil
}

// ImportItems loads all positions at once. Equipment already on the tour stays
// untouched, so repeating the import never creates duplicates. What other tours
// of the same project and direction already carry is deducted.
func (s *OrderService) ImportItems(ctx context.Context, orderID, tenantID uuid.UUID, in ImportInput) (*ImportResult, error) {
	if len(in.Items) == 0 || len(in.Items) > 500 {
		return nil, domain.ErrInvalidImport
	}
	wanted, seen := make([]*domain.TransportItem, 0, len(in.Items)), map[uuid.UUID]bool{}
	for _, input := range in.Items {
		item, err := input.newItem(orderID, tenantID)
		if err != nil {
			return nil, err
		}
		if seen[item.EquipmentID] {
			return nil, domain.ErrInvalidImport
		}
		seen[item.EquipmentID] = true
		wanted = append(wanted, item)
	}
	result := &ImportResult{Added: []*domain.TransportItem{}, Existing: []*domain.TransportItem{}, Elsewhere: []ElsewhereItem{}}
	err := s.changeLoad(ctx, orderID, tenantID, func(ctx context.Context, order *domain.TransportOrder, items []*domain.TransportItem) error {
		elsewhere, err := s.Items.LoadedElsewhere(ctx, order)
		if err != nil {
			return err
		}
		loaded := make(map[uuid.UUID]*domain.TransportItem, len(items))
		for _, item := range items {
			loaded[item.EquipmentID] = item
		}
		for _, item := range wanted {
			remaining := max(item.Quantity-elsewhere[item.EquipmentID], 0)
			if remaining < item.Quantity {
				result.Elsewhere = append(result.Elsewhere, ElsewhereItem{
					EquipmentID: item.EquipmentID, EquipmentName: item.EquipmentName,
					Wanted: item.Quantity, Loaded: elsewhere[item.EquipmentID], Remaining: remaining,
				})
			}
			if existing := loaded[item.EquipmentID]; existing != nil {
				result.Existing = append(result.Existing, existing)
				continue
			}
			if remaining == 0 {
				continue
			}
			item.Quantity = remaining
			if err := s.Items.Create(ctx, item); err != nil {
				return err
			}
			result.Added = append(result.Added, item)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("import items: %w", err)
	}
	return result, nil
}

// UpdateItem changes quantity, weight, volume and notes of a load position.
func (s *OrderService) UpdateItem(ctx context.Context, orderID, itemID, tenantID uuid.UUID, in ItemInput) (*domain.TransportItem, error) {
	var updated *domain.TransportItem
	err := s.changeLoad(ctx, orderID, tenantID, func(ctx context.Context, _ *domain.TransportOrder, items []*domain.TransportItem) error {
		for _, existing := range items {
			if existing.ID == itemID {
				updated = existing
			}
		}
		if updated == nil {
			return domain.ErrItemNotFound
		}
		updated.Quantity, updated.WeightKg, updated.VolumeM3 = in.Quantity, in.WeightKg, in.VolumeM3
		updated.Notes = strings.TrimSpace(in.Notes)
		if err := updated.Validate(); err != nil {
			return err
		}
		return s.Items.Update(ctx, updated)
	})
	if err != nil {
		return nil, fmt.Errorf("update item: %w", err)
	}
	return updated, nil
}

// RemoveItem takes a load position off a tour that has not departed yet.
func (s *OrderService) RemoveItem(ctx context.Context, orderID, itemID, tenantID uuid.UUID) error {
	err := s.changeLoad(ctx, orderID, tenantID, func(ctx context.Context, _ *domain.TransportOrder, _ []*domain.TransportItem) error {
		return s.Items.Delete(ctx, itemID, orderID, tenantID)
	})
	if err != nil {
		return fmt.Errorf("remove item: %w", err)
	}
	return nil
}

// changeLoad runs fn while the order is locked, so the load cannot change
// between the weight check and the departure.
func (s *OrderService) changeLoad(ctx context.Context, orderID, tenantID uuid.UUID, fn func(context.Context, *domain.TransportOrder, []*domain.TransportItem) error) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		order, err := s.lockedOrder(ctx, orderID, tenantID)
		if err != nil {
			return err
		}
		if err := order.Editable(); err != nil {
			return err
		}
		items, err := s.Items.ListByOrder(ctx, orderID, tenantID)
		if err != nil {
			return err
		}
		return fn(ctx, order, items)
	})
}

// ListItems returns all items for a tour.
func (s *OrderService) ListItems(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportItem, error) {
	if _, err := s.GetByID(ctx, orderID, tenantID); err != nil {
		return nil, err
	}
	return s.Items.ListByOrder(ctx, orderID, tenantID)
}

// CapacityCheck checks if all items in a tour fit into the assigned vehicle.
func (s *OrderService) CapacityCheck(ctx context.Context, orderID, tenantID uuid.UUID) (*domain.CapacityCheckResult, error) {
	order, err := s.GetByID(ctx, orderID, tenantID)
	if err != nil {
		return nil, err
	}
	if order.VehicleID == nil {
		return nil, domain.ErrNoVehicleAssigned
	}
	vehicle, err := s.Vehicles.GetByID(ctx, *order.VehicleID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("capacity check: vehicle: %w", err)
	}
	items, err := s.Items.ListByOrder(ctx, orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("capacity check: items: %w", err)
	}
	return domain.CheckCapacity(vehicle, items), nil
}

// AddCost adds a cost entry to a tour; invoices often arrive after completion,
// so costs are accepted in every status.
func (s *OrderService) AddCost(ctx context.Context, orderID, tenantID uuid.UUID, in CostInput) (*domain.TransportCost, error) {
	cost := &domain.TransportCost{
		ID: uuid.New(), TenantID: tenantID, OrderID: orderID,
		CostType: in.CostType, AmountCents: in.AmountCents, Notes: strings.TrimSpace(in.Notes),
	}
	if err := cost.Validate(); err != nil {
		return nil, err
	}
	if _, err := s.GetByID(ctx, orderID, tenantID); err != nil {
		return nil, err
	}
	if err := s.Costs.Create(ctx, cost); err != nil {
		return nil, fmt.Errorf("add cost: %w", err)
	}
	return cost, nil
}

// RemoveCost deletes a wrongly entered cost entry.
func (s *OrderService) RemoveCost(ctx context.Context, orderID, costID, tenantID uuid.UUID) error {
	return s.Costs.Delete(ctx, costID, orderID, tenantID)
}

// ListCosts returns all cost entries for a tour.
func (s *OrderService) ListCosts(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportCost, error) {
	if _, err := s.GetByID(ctx, orderID, tenantID); err != nil {
		return nil, err
	}
	return s.Costs.ListByOrder(ctx, orderID, tenantID)
}

// AddNote appends a note to the tour log.
func (s *OrderService) AddNote(ctx context.Context, orderID, tenantID uuid.UUID, actor domain.Actor, in NoteInput) error {
	note := strings.TrimSpace(in.Note)
	if note == "" || len([]rune(note)) > 2000 {
		return domain.ErrInvalidNote
	}
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		order, err := s.lockedOrder(ctx, orderID, tenantID)
		if err != nil {
			return err
		}
		if err := order.AuthorizeWork(actor); err != nil {
			return err
		}
		return s.log(ctx, order, actor, domain.OrderEvent{Kind: domain.EventNote, Note: note})
	})
}

// ListEvents returns the tour log in chronological order.
func (s *OrderService) ListEvents(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.OrderEvent, error) {
	if _, err := s.GetByID(ctx, orderID, tenantID); err != nil {
		return nil, err
	}
	return s.Events.ListByOrder(ctx, orderID, tenantID)
}
