package domain

import (
	"context"

	"github.com/google/uuid"
)

type ScheduleRepository interface {
	Create(ctx context.Context, schedule *MaintenanceSchedule) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*MaintenanceSchedule, error)
	List(ctx context.Context, tenantID uuid.UUID, filter ScheduleFilter) ([]*MaintenanceSchedule, int64, error)
	// Modify sperrt den Plan, wendet change an und speichert das Ergebnis in einer Transaktion.
	Modify(ctx context.Context, id, tenantID uuid.UUID, change func(*MaintenanceSchedule) error) (*MaintenanceSchedule, error)
	// CreateDueTasks erzeugt für fällige aktive Pläne aller Mandanten je eine Aufgabe.
	CreateDueTasks(ctx context.Context, today string, limit int) (int, error)
}

// TaskChange beschreibt die Folgen einer Aufgabenänderung.
type TaskChange struct {
	Log MaintenanceLog
	// Schedule schreibt den zugehörigen Wartungsplan in derselben Transaktion fort.
	Schedule func(*MaintenanceSchedule)
}

type TaskRepository interface {
	// Create speichert Aufgabe und Verlaufseintrag gemeinsam.
	Create(ctx context.Context, task *MaintenanceTask, log MaintenanceLog) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*MaintenanceTask, error)
	List(ctx context.Context, tenantID uuid.UUID, filter TaskFilter) ([]*MaintenanceTask, int64, error)
	// Modify sperrt die Aufgabe und speichert Änderung, Verlauf und Plan gemeinsam.
	Modify(ctx context.Context, id, tenantID uuid.UUID, change func(*MaintenanceTask) (TaskChange, error)) (*MaintenanceTask, error)
	RepairCosts(ctx context.Context, tenantID uuid.UUID, from, to string) ([]RepairCost, error)
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}

// HoldRepository kennt zu jedem Vorgang Sperrgrund und Sperrzustand.
type HoldRepository interface {
	// List liefert bestehende Sperrgründe und noch aktive Sperren; equipmentID grenzt optional ein.
	List(ctx context.Context, tenantID uuid.UUID, equipmentID *uuid.UUID) ([]EquipmentLock, error)
	// Find liefert ErrHoldNotFound, wenn es den Vorgang nicht gibt.
	Find(ctx context.Context, tenantID, referenceID uuid.UUID) (*EquipmentLock, error)
	// SetActive vermerkt den Zustand der Sperre im Inventar.
	SetActive(ctx context.Context, tenantID uuid.UUID, lock EquipmentLock) error
}

// Inventory ist der Inventar-Dienst. Alle Aufrufe laufen mit dem Token des Benutzers.
type Inventory interface {
	Equipment(ctx context.Context, authorization string, tenantID, id uuid.UUID) (*Equipment, error)
	// PlaceHold setzt oder ändert eine Sperre und darf beliebig oft wiederholt werden.
	PlaceHold(ctx context.Context, authorization string, hold Hold) error
	// ReleaseHold ist auch dann erfolgreich, wenn die Sperre schon fehlt.
	ReleaseHold(ctx context.Context, authorization string, equipmentID, referenceID uuid.UUID) error
	ListHolds(ctx context.Context, authorization string, equipmentID uuid.UUID) ([]Hold, error)
	// ListAllHolds liefert die Sperren aller Geräte vollständig oder einen Fehler.
	ListAllHolds(ctx context.Context, authorization string) ([]Hold, error)
}

// Crew ist der Crew-Dienst.
type Crew interface {
	Member(ctx context.Context, authorization string, tenantID, id uuid.UUID) error
}

type LogRepository interface {
	ListByTask(ctx context.Context, taskID uuid.UUID, tenantID uuid.UUID, filter LogFilter) ([]*MaintenanceLog, int64, error)
}

// ECheckRepository defines persistence operations for ECheckRecord aggregates.
type ECheckRepository interface {
	// Find liefert nil, wenn es das Protokoll nicht gibt.
	Find(ctx context.Context, id, tenantID uuid.UUID) (*ECheckRecord, error)
	Create(ctx context.Context, record *ECheckRecord) error
	List(ctx context.Context, tenantID uuid.UUID, filter ECheckFilter) ([]*ECheckRecord, int64, error)
	ListOverdue(ctx context.Context, tenantID uuid.UUID, today string) ([]*ECheckRecord, error)
	ListByEquipment(ctx context.Context, equipmentID uuid.UUID, tenantID uuid.UUID) ([]*ECheckRecord, error)
}

type DashboardRepository interface {
	Stats(ctx context.Context, tenantID uuid.UUID, today string) (*DashboardStats, error)
}
