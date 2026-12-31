package application

import (
	"context"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// DashboardService liefert Kennzahlen und Verleihsperren.
type DashboardService struct {
	repo     domain.DashboardRepository
	holds    *HoldService
	calendar Calendar
}

func NewDashboardService(repo domain.DashboardRepository, holds *HoldService, calendar Calendar) *DashboardService {
	return &DashboardService{repo: repo, holds: holds, calendar: calendar}
}

func (s *DashboardService) Load(ctx context.Context, actor Actor) (*domain.Dashboard, error) {
	stats, err := s.repo.Stats(ctx, actor.TenantID, s.calendar.Today())
	if err != nil {
		return nil, err
	}
	locks, verified, err := s.holds.All(ctx, actor)
	if err != nil {
		return nil, err
	}
	return &domain.Dashboard{Stats: *stats, Locks: locks, LocksVerified: verified}, nil
}
