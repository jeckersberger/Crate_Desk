package application

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// WithProjectLock runs the public mutation under the repository's durable lock.
// There is deliberately no process-local mutex or unlocked production fallback.
func (s *ProjectService) WithProjectLock(ctx context.Context, id, tenant uuid.UUID, fn func(context.Context) error) error {
	locker, ok := s.projectRepo.(domain.ProjectLocker)
	if !ok {
		return apperrors.New("PROJECT_LOCK_UNAVAILABLE", "Das Projekt kann gerade nicht geändert werden. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	return locker.WithProjectLock(ctx, id, tenant, fn)
}

func (s *ProjectService) RequireLegacyMaterialReconciled(ctx context.Context, id, tenant uuid.UUID) error {
	guard, ok := s.projectRepo.(domain.LegacyMaterialGuard)
	if !ok {
		return apperrors.New("LEGACY_MATERIAL_CHECK_UNAVAILABLE", "Prüfung alter Materialdaten nicht verfügbar", http.StatusServiceUnavailable)
	}
	return guard.RequireLegacyMaterialReconciled(ctx, id, tenant)
}

func (s *ProjectService) RequireReservationHistoryPreserved(ctx context.Context, id, tenant uuid.UUID) error {
	guard, ok := s.projectRepo.(domain.ReservationHistoryGuard)
	if !ok {
		return apperrors.New("RESERVATION_HISTORY_CHECK_UNAVAILABLE", "Reservierungshistorie konnte nicht geprüft werden", 503)
	}
	return guard.RequireReservationHistoryPreserved(ctx, id, tenant)
}
