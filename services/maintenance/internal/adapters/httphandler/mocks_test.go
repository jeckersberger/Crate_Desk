package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

type mockScheduleRepo struct {
	domain.ScheduleRepository
	filter domain.ScheduleFilter
	err    error
}

func (m *mockScheduleRepo) Create(context.Context, *domain.MaintenanceSchedule) error { return m.err }
func (m *mockScheduleRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.MaintenanceSchedule, error) {
	return &domain.MaintenanceSchedule{ID: id, TenantID: tenantID, Name: "Monatsprüfung"}, m.err
}
func (m *mockScheduleRepo) List(_ context.Context, _ uuid.UUID, f domain.ScheduleFilter) ([]*domain.MaintenanceSchedule, int64, error) {
	m.filter = f
	return nil, 0, m.err
}
func (m *mockScheduleRepo) Modify(_ context.Context, id, tenantID uuid.UUID, change func(*domain.MaintenanceSchedule) error) (*domain.MaintenanceSchedule, error) {
	schedule := &domain.MaintenanceSchedule{ID: id, TenantID: tenantID, EquipmentID: uuid.New(), Name: "Plan", IntervalDays: 30, NextDueAt: "2026-05-01", IsActive: true}
	return schedule, change(schedule)
}

type mockTaskRepo struct {
	filter domain.TaskFilter
	status string
	err    error
}

func (m *mockTaskRepo) task(id, tenantID uuid.UUID) *domain.MaintenanceTask {
	status := m.status
	if status == "" {
		status = "pending"
	}
	return &domain.MaintenanceTask{ID: id, TenantID: tenantID, EquipmentID: uuid.New(), Title: "Verstärker", TaskType: "repair", Status: status, Priority: "medium"}
}
func (m *mockTaskRepo) Create(context.Context, *domain.MaintenanceTask, domain.MaintenanceLog) error {
	return m.err
}
func (m *mockTaskRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.MaintenanceTask, error) {
	return m.task(id, tenantID), m.err
}
func (m *mockTaskRepo) List(_ context.Context, tenantID uuid.UUID, f domain.TaskFilter) ([]*domain.MaintenanceTask, int64, error) {
	m.filter = f
	return []*domain.MaintenanceTask{m.task(uuid.New(), tenantID)}, 1, m.err
}
func (m *mockTaskRepo) Modify(_ context.Context, id, tenantID uuid.UUID, change func(*domain.MaintenanceTask) (domain.TaskChange, error)) (*domain.MaintenanceTask, error) {
	task := m.task(id, tenantID)
	_, err := change(task)
	return task, err
}
func (m *mockTaskRepo) Delete(context.Context, uuid.UUID, uuid.UUID) error { return m.err }

type mockLogRepo struct{}

func (mockLogRepo) ListByTask(context.Context, uuid.UUID, uuid.UUID, domain.LogFilter) ([]*domain.MaintenanceLog, int64, error) {
	return nil, 0, nil
}

type mockECheckRepo struct{}

func (mockECheckRepo) Find(context.Context, uuid.UUID, uuid.UUID) (*domain.ECheckRecord, error) {
	return nil, nil
}

func (mockECheckRepo) Create(context.Context, *domain.ECheckRecord) error { return nil }
func (mockECheckRepo) List(context.Context, uuid.UUID, domain.ECheckFilter) ([]*domain.ECheckRecord, int64, error) {
	return nil, 0, nil
}
func (mockECheckRepo) ListOverdue(context.Context, uuid.UUID, string) ([]*domain.ECheckRecord, error) {
	return nil, nil
}
func (mockECheckRepo) ListByEquipment(context.Context, uuid.UUID, uuid.UUID) ([]*domain.ECheckRecord, error) {
	return nil, nil
}

type mockDashboardRepo struct{}

func (mockDashboardRepo) Stats(context.Context, uuid.UUID, string) (*domain.DashboardStats, error) {
	return &domain.DashboardStats{TestsThisMonth: 4}, nil
}

type mockHoldRepo struct{ lock domain.EquipmentLock }

func (m *mockHoldRepo) List(context.Context, uuid.UUID, *uuid.UUID) ([]domain.EquipmentLock, error) {
	return []domain.EquipmentLock{m.lock}, nil
}
func (m *mockHoldRepo) Find(_ context.Context, _, referenceID uuid.UUID) (*domain.EquipmentLock, error) {
	if m.lock.ReferenceID != referenceID {
		return nil, domain.ErrHoldNotFound
	}
	return &m.lock, nil
}
func (m *mockHoldRepo) SetActive(_ context.Context, _ uuid.UUID, lock domain.EquipmentLock) error {
	m.lock = lock
	return nil
}

// mockRemote steht für Inventar und Crew.
type mockRemote struct{ holds []domain.Hold }

func (m *mockRemote) Equipment(_ context.Context, _ string, _, id uuid.UUID) (*domain.Equipment, error) {
	return &domain.Equipment{ID: id, Quantity: 4}, nil
}
func (m *mockRemote) PlaceHold(_ context.Context, _ string, hold domain.Hold) error {
	m.holds = []domain.Hold{hold}
	return nil
}
func (m *mockRemote) ReleaseHold(context.Context, string, uuid.UUID, uuid.UUID) error {
	m.holds = nil
	return nil
}
func (m *mockRemote) ListHolds(context.Context, string, uuid.UUID) ([]domain.Hold, error) {
	return m.holds, nil
}
func (m *mockRemote) ListAllHolds(context.Context, string) ([]domain.Hold, error) {
	return m.holds, nil
}
func (m *mockRemote) Member(context.Context, string, uuid.UUID, uuid.UUID) error { return nil }

func (m *mockTaskRepo) RepairCosts(context.Context, uuid.UUID, string, string) ([]domain.RepairCost, error) {
	return []domain.RepairCost{}, m.err
}
