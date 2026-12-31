package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

const dateLayout = "2006-01-02"

// KPIService berechnet und liest Tageswerte der Kennzahlen.
type KPIService struct {
	repo   domain.KPISnapshotRepository
	source domain.MetricsSource
	logger zerolog.Logger
}

func NewKPIService(repo domain.KPISnapshotRepository, source domain.MetricsSource, logger zerolog.Logger) *KPIService {
	return &KPIService{repo, source, logger.With().Str("service", "kpi").Logger()}
}

// GetLatest liefert den neuesten Tageswert oder nil, wenn noch nie gerechnet wurde.
func (s *KPIService) GetLatest(ctx context.Context, tenantID uuid.UUID) (*domain.KPISnapshot, error) {
	snapshot, err := s.repo.GetLatest(ctx, tenantID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, nil
	}
	return snapshot, err
}

// GetHistory liefert die Tageswerte eines Zeitraums, ohne Angabe des letzten Monats.
func (s *KPIService) GetHistory(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.KPISnapshot, error) {
	now := time.Now()
	if from == "" {
		from = now.AddDate(0, -1, 0).Format(dateLayout)
	}
	if to == "" {
		to = now.Format(dateLayout)
	}
	for _, value := range []string{from, to} {
		if _, err := time.Parse(dateLayout, value); err != nil {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Der Zeitraum ist ungültig.")
		}
	}
	if from > to {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Der Beginn des Zeitraums liegt nach dem Ende.")
	}
	return s.repo.GetHistory(ctx, tenantID, from, to)
}

// Refresh rechnet die Kennzahlen aus den anderen Diensten neu und speichert sie als heutigen Tageswert.
func (s *KPIService) Refresh(ctx context.Context, tenantID uuid.UUID, authorization string) (*domain.KPISnapshot, error) {
	now := time.Now()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	metrics, err := s.source.Collect(ctx, authorization, first.Format(dateLayout), first.AddDate(0, 1, -1).Format(dateLayout))
	if err != nil {
		return nil, err
	}
	snapshot := domain.NewKPISnapshot(tenantID, now, metrics)
	if err := s.repo.Upsert(ctx, snapshot); err != nil {
		return nil, err
	}
	s.logger.Info().Str("date", snapshot.SnapshotDate).Msg("KPI snapshot refreshed")
	return snapshot, nil
}
