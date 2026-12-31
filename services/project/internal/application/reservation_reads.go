package application

import (
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"sort"
)

func reservationFromRequirement(r rental.Requirement, tenant uuid.UUID) *domain.Reservation {
	item := &domain.Reservation{ID: r.ID, TenantID: tenant, ProjectID: r.ProjectID, EquipmentID: r.EquipmentID, Quantity: r.Quantity, Status: r.Status, RentalRequirementID: &r.ID, RentalRevision: r.Revision, AllocationID: r.AllocationID}
	item.SetPeriod(r.StartsAt, r.EndsAt)
	return item
}

func (s *ReservationService) ListAuthoritative(ctx context.Context, auth string, tenant uuid.UUID, project, equipment *uuid.UUID) ([]*domain.Reservation, error) {
	if project != nil {
		if _, err := s.projectRepo.GetByID(ctx, *project, tenant); err != nil {
			return nil, err
		}
	}
	if s.core == nil {
		return nil, reservationUnavailable()
	}
	requirements, err := s.core.ListRequirements(ctx, auth, project, equipment)
	if err != nil {
		return nil, err
	}
	local, err := s.reservationRepo.List(ctx, tenant)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*domain.Reservation)
	for _, r := range local {
		if project != nil && r.ProjectID != *project || equipment != nil && r.EquipmentID != *equipment {
			continue
		}
		copy := *r
		copy.ReconciliationRequired = copy.RentalRequirementID == nil
		byID[r.ID] = &copy
	}
	seen := make(map[uuid.UUID]bool)
	for _, r := range requirements {
		if r.Kind != rental.RequirementReservation {
			continue
		}
		if project != nil && r.ProjectID != *project || equipment != nil && r.EquipmentID != *equipment {
			return nil, apperrors.New("RENTAL_INVALID_RESPONSE", "Ungültiger Reservierungsfilter in Antwort", 502)
		}
		item := reservationFromRequirement(r, tenant)
		if existing := byID[r.ID]; existing != nil {
			item.CreatedAt = existing.CreatedAt
		}
		byID[r.ID] = item
		seen[r.ID] = true
	}
	items := make([]*domain.Reservation, 0, len(byID))
	for id, r := range byID {
		// Never silently substitute a stale mapped projection when core evidence is missing.
		if r.RentalRequirementID != nil && !seen[id] {
			return nil, apperrors.New("RENTAL_INCONSISTENT", "Reservierung konnte nicht mit dem Bestand abgeglichen werden", 503)
		}
		items = append(items, r)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].StartsAt.Equal(items[j].StartsAt) {
			return items[i].ID.String() < items[j].ID.String()
		}
		return items[i].StartsAt.Before(items[j].StartsAt)
	})
	return items, nil
}

func (s *ReservationService) GetAuthoritative(ctx context.Context, auth string, id, tenant uuid.UUID) (*domain.Reservation, error) {
	// A known reservation only needs the demand of its own project. The full list
	// remains the fallback for one that has no local projection yet.
	var project *uuid.UUID
	if local, err := s.reservationRepo.GetByID(ctx, id, tenant); err == nil && local != nil && local.ProjectID != uuid.Nil {
		project = &local.ProjectID
	}
	items, err := s.ListAuthoritative(ctx, auth, tenant, project, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range items {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, apperrors.ErrNotFound
}
