package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/ai/internal/domain"
)

type mockPredRepo struct {
	createFn  func(ctx context.Context, p *domain.AIPrediction) error
	getByIDFn func(ctx context.Context, id, tid uuid.UUID) (*domain.AIPrediction, error)
	listFn    func(ctx context.Context, tid uuid.UUID, f domain.PredictionFilter) ([]*domain.AIPrediction, int64, error)
}

func (m *mockPredRepo) Create(ctx context.Context, p *domain.AIPrediction) error {
	if m.createFn != nil {
		return m.createFn(ctx, p)
	}
	return nil
}
func (m *mockPredRepo) GetByID(ctx context.Context, id, tid uuid.UUID) (*domain.AIPrediction, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tid)
	}
	return &domain.AIPrediction{ID: id, TenantID: tid, Type: "demand"}, nil
}
func (m *mockPredRepo) List(ctx context.Context, tid uuid.UUID, f domain.PredictionFilter) ([]*domain.AIPrediction, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tid, f)
	}
	return []*domain.AIPrediction{}, 0, nil
}

type mockSugRepo struct {
	createFn  func(ctx context.Context, s *domain.AISuggestion) error
	getByIDFn func(ctx context.Context, id, tid uuid.UUID) (*domain.AISuggestion, error)
	listFn    func(ctx context.Context, tid uuid.UUID, f domain.SuggestionFilter) ([]*domain.AISuggestion, int64, error)
	updateFn  func(ctx context.Context, s *domain.AISuggestion) error
}

func (m *mockSugRepo) Create(ctx context.Context, s *domain.AISuggestion) error {
	if m.createFn != nil {
		return m.createFn(ctx, s)
	}
	return nil
}
func (m *mockSugRepo) GetByID(ctx context.Context, id, tid uuid.UUID) (*domain.AISuggestion, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tid)
	}
	return &domain.AISuggestion{ID: id, TenantID: tid, Status: "pending", Title: "Add speakers"}, nil
}
func (m *mockSugRepo) List(ctx context.Context, tid uuid.UUID, f domain.SuggestionFilter) ([]*domain.AISuggestion, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tid, f)
	}
	return []*domain.AISuggestion{}, 0, nil
}
func (m *mockSugRepo) Update(ctx context.Context, s *domain.AISuggestion) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, s)
	}
	return nil
}

type mockTDRepo struct {
	createFn func(ctx context.Context, td *domain.AITrainingData) error
	listFn   func(ctx context.Context, tid uuid.UUID, f domain.TrainingDataFilter) ([]*domain.AITrainingData, int64, error)
}

func (m *mockTDRepo) Create(ctx context.Context, td *domain.AITrainingData) error {
	if m.createFn != nil {
		return m.createFn(ctx, td)
	}
	return nil
}
func (m *mockTDRepo) List(ctx context.Context, tid uuid.UUID, f domain.TrainingDataFilter) ([]*domain.AITrainingData, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tid, f)
	}
	return []*domain.AITrainingData{}, 0, nil
}
