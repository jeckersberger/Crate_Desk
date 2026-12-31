package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	TaskPending    = "pending"
	TaskInProgress = "in_progress"
	TaskCompleted  = "completed"
	TaskCancelled  = "cancelled"

	TaskTypeMaintenance = "maintenance"
	TaskTypeRepair      = "repair"

	PriorityMedium = "medium"
)

type MaintenanceTask struct {
	ID          uuid.UUID       `json:"id"`
	TenantID    uuid.UUID       `json:"tenant_id"`
	ScheduleID  *uuid.UUID      `json:"schedule_id,omitempty"`
	EquipmentID uuid.UUID       `json:"equipment_id"`
	TaskType    string          `json:"task_type"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	Status      string          `json:"status"`
	Priority    string          `json:"priority"`
	AssignedTo  *uuid.UUID      `json:"assigned_to,omitempty"`
	DueDate     string          `json:"due_date,omitempty"`
	StartedAt   *time.Time      `json:"started_at,omitempty"`
	CompletedAt *time.Time      `json:"completed_at,omitempty"`
	Cost        int64           `json:"cost"` // Cent
	Notes       string          `json:"notes,omitempty"`
	Checklist   []ChecklistItem `json:"checklist"`
	// CompletionNotes hält fest, was beim Abschluss festgestellt oder erledigt wurde.
	CompletionNotes string `json:"completion_notes,omitempty"`
	// ScheduleDueOn ist die Planfälligkeit, für die der Dienst die Aufgabe erzeugt hat.
	ScheduleDueOn string `json:"schedule_due_on,omitempty"`
	// HoldActive: Im Inventar ist wegen dieser Reparatur eine Verleihsperre gesetzt.
	HoldActive   bool       `json:"hold_active"`
	HoldQuantity int        `json:"hold_quantity"`
	CreatedBy    *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type TaskFilter struct {
	Page        int
	PerPage     int
	EquipmentID *uuid.UUID
	ScheduleID  *uuid.UUID
	Status      string
	TaskType    string
	State       string // "open", "closed" oder leer
}

var taskTransitions = map[string][]string{
	TaskPending:    {TaskInProgress, TaskCompleted, TaskCancelled},
	TaskInProgress: {TaskPending, TaskCompleted, TaskCancelled},
	TaskCancelled:  {TaskPending},
	TaskCompleted:  {},
}

func ValidTaskStatus(status string) bool {
	_, ok := taskTransitions[status]
	return ok
}

func ValidTaskType(taskType string) bool {
	return taskType == TaskTypeMaintenance || taskType == TaskTypeRepair
}

// CleanPriority prüft die Priorität; "normal" ist die frühere Schreibweise von "medium".
func CleanPriority(priority string) (string, error) {
	switch priority {
	case "", "normal":
		return PriorityMedium, nil
	case "low", PriorityMedium, "high", "critical":
		return priority, nil
	}
	return "", ErrInvalidPriority
}

// IsOpen meldet, ob an der Aufgabe noch gearbeitet werden kann.
func (t *MaintenanceTask) IsOpen() bool {
	return t.Status == TaskPending || t.Status == TaskInProgress
}

// NeedsHold meldet, ob das Gerät wegen dieser Aufgabe nicht verliehen werden darf.
func (t *MaintenanceTask) NeedsHold() bool { return t.TaskType == TaskTypeRepair && t.IsOpen() }

// Lock beschreibt die Aufgabe als Sperrgrund.
func (t *MaintenanceTask) Lock() EquipmentLock {
	return EquipmentLock{EquipmentID: t.EquipmentID, Reason: LockOpenRepair, ReferenceID: t.ID, Detail: t.Title,
		Needed: t.NeedsHold(), Active: t.HoldActive, Quantity: t.HoldQuantity}
}

// SameRequest vergleicht die Angaben beim Anlegen, um eine Wiederholung zu erkennen.
func (t *MaintenanceTask) SameRequest(other *MaintenanceTask) bool {
	return t.EquipmentID == other.EquipmentID && t.TaskType == other.TaskType && t.Title == other.Title &&
		t.Description == other.Description && t.Priority == other.Priority && t.DueDate == other.DueDate
}

// Validate bereinigt und prüft alle frei eingebbaren Felder.
func (t *MaintenanceTask) Validate() error {
	var err error
	if t.EquipmentID == uuid.Nil {
		return ErrEquipmentRequired
	}
	if t.Title, err = cleanName(t.Title, ErrTitleRequired); err != nil {
		return err
	}
	if !ValidTaskType(t.TaskType) {
		return ErrInvalidTaskType
	}
	if t.Priority, err = CleanPriority(t.Priority); err != nil {
		return err
	}
	if t.DueDate = strings.TrimSpace(t.DueDate); t.DueDate != "" {
		if t.DueDate, err = CleanDate(t.DueDate); err != nil {
			return err
		}
	}
	if t.Cost < 0 {
		return ErrInvalidCost
	}
	if t.Checklist, err = CleanChecklist(t.Checklist); err != nil {
		return err
	}
	return nil
}

// ChangeStatus wechselt den Status nach den erlaubten Übergängen und liefert
// die Aktion für den Verlauf. Abschließen geht nur über Complete.
func (t *MaintenanceTask) ChangeStatus(next string, now time.Time) (string, error) {
	if !ValidTaskStatus(next) {
		return "", ErrInvalidStatus
	}
	if next == TaskCompleted {
		return "", ErrUseComplete
	}
	if !t.allows(next) {
		return "", ErrInvalidTransition
	}
	action := map[string]string{TaskInProgress: "started", TaskCancelled: "cancelled", TaskPending: "paused"}[next]
	if t.Status == TaskCancelled {
		action = "reopened"
	}
	if next == TaskInProgress && t.StartedAt == nil {
		t.StartedAt = &now
	}
	t.Status = next
	return action, nil
}

// Complete schließt die Aufgabe ab. Offene Prüfpunkte brauchen eine Begründung.
func (t *MaintenanceTask) Complete(now time.Time) error {
	if t.Status == TaskCompleted {
		return ErrTaskAlreadyCompleted
	}
	if !t.allows(TaskCompleted) {
		return ErrInvalidTransition
	}
	t.CompletionNotes = strings.TrimSpace(t.CompletionNotes)
	if err := t.Validate(); err != nil {
		return err
	}
	for _, item := range t.Checklist {
		if !item.Done && t.CompletionNotes == "" {
			return ErrOpenChecklist
		}
	}
	t.Status, t.CompletedAt = TaskCompleted, &now
	return nil
}

func (t *MaintenanceTask) allows(next string) bool {
	for _, candidate := range taskTransitions[t.Status] {
		if candidate == next {
			return true
		}
	}
	return false
}
