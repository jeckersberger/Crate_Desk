package domain

import (
	"context"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Berlin without system data
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const (
	TaskOpen       = "open"
	TaskInProgress = "in_progress"
	TaskDone       = "done"

	TaskPriorityNormal = "normal"

	TaskAssigned = "assigned"
	TaskDue      = "due"

	maxTaskTitle       = 200
	maxTaskDescription = 5000
)

// Task errors carry their HTTP status, so the text reaches the user unchanged.
var (
	ErrTaskNotFound    = errors.Wrap(errors.ErrNotFound, "Die Aufgabe wurde nicht gefunden.")
	ErrTaskForbidden   = errors.Wrap(errors.ErrForbidden, "Diese Aufgabe dürfen Sie nicht ändern.")
	ErrTaskChanged     = errors.New("TASK_CHANGED", "Die Aufgabe wurde inzwischen geändert. Bitte neu laden.", http.StatusConflict)
	ErrTaskTitle       = errors.Wrap(errors.ErrBadRequest, "Bitte einen Titel mit höchstens 200 Zeichen eingeben.")
	ErrTaskDescription = errors.Wrap(errors.ErrBadRequest, "Die Beschreibung darf höchstens 5000 Zeichen lang sein.")
	ErrTaskStatus      = errors.Wrap(errors.ErrBadRequest, "Bitte Offen, In Arbeit oder Erledigt wählen.")
	ErrTaskPriority    = errors.Wrap(errors.ErrBadRequest, "Bitte eine niedrige, normale oder hohe Priorität wählen.")
	ErrTaskDue         = errors.Wrap(errors.ErrBadRequest, "Das Datum oder die Uhrzeit ist ungültig. Eine Uhrzeit braucht immer ein Datum.")
	ErrTaskView        = errors.Wrap(errors.ErrBadRequest, "Diese Ansicht gibt es nicht.")
	ErrTaskAssignee    = errors.New("ASSIGNEE_NOT_FOUND", "Die gewählte Person gibt es nicht mehr oder ihr Zugang ist gesperrt.", http.StatusBadRequest)
	ErrTaskProject     = errors.New("PROJECT_NOT_FOUND", "Das gewählte Projekt wurde nicht gefunden.", http.StatusBadRequest)
	ErrTaskCustomer    = errors.New("CUSTOMER_NOT_FOUND", "Der gewählte Kunde wurde nicht gefunden.", http.StatusBadRequest)
	ErrTaskEquipment   = errors.New("EQUIPMENT_NOT_FOUND", "Das gewählte Gerät wurde nicht gefunden.", http.StatusBadRequest)
	ErrTaskReference   = errors.New("REFERENCE_UNAVAILABLE", "Person, Kunde oder Gerät konnten gerade nicht geprüft werden. Es wurde nichts gespeichert; bitte erneut versuchen.", http.StatusServiceUnavailable)
)

// Berlin is the time zone in which users enter and read deadlines.
var Berlin = mustZone("Europe/Berlin")

func mustZone(name string) *time.Location {
	zone, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return zone
}

// Task is a piece of work with an optional responsible person and deadline.
type Task struct {
	ID              uuid.UUID  `json:"id"`
	TenantID        uuid.UUID  `json:"tenant_id"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Status          string     `json:"status"`
	Priority        string     `json:"priority"`
	AssigneeID      *uuid.UUID `json:"assignee_id,omitempty"`
	AssigneeName    string     `json:"assignee_name"`
	DueDate         string     `json:"due_date"` // YYYY-MM-DD or empty
	DueTime         string     `json:"due_time"` // HH:MM or empty
	DueAt           *time.Time `json:"-"`
	OverdueAt       *time.Time `json:"-"`
	Overdue         bool       `json:"overdue"`
	ProjectID       *uuid.UUID `json:"project_id,omitempty"`
	ProjectName     string     `json:"project_name"`
	CustomerID      *uuid.UUID `json:"customer_id,omitempty"`
	CustomerName    string     `json:"customer_name"`
	EquipmentID     *uuid.UUID `json:"equipment_id,omitempty"`
	EquipmentName   string     `json:"equipment_name"`
	CreatedBy       uuid.UUID  `json:"created_by"`
	CreatedByName   string     `json:"created_by_name"`
	CompletedBy     *uuid.UUID `json:"completed_by,omitempty"`
	CompletedByName string     `json:"completed_by_name"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	Revision        int64      `json:"revision"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	// What the signed-in user may do with this task.
	CanEdit   bool `json:"can_edit"`
	CanDelete bool `json:"can_delete"`
}

// TaskActor is the signed-in user.
type TaskActor struct {
	TenantID      uuid.UUID
	UserID        uuid.UUID
	Role          string
	Email         string
	Authorization string
}

func (a TaskActor) manages() bool { return a.Role == "admin" || a.Role == "manager" }

// CanCreate excludes freelancers, who only work off what is assigned to them.
func (a TaskActor) CanCreate() bool { return a.manages() || a.Role == "user" }

// Scope limits every query to the tasks the user may see.
func (a TaskActor) Scope() TaskScope {
	return TaskScope{TenantID: a.TenantID, UserID: a.UserID, All: a.manages(), Team: a.Role == "user"}
}

// TaskScope: All sees everything of the tenant, Team additionally to the own
// tasks those created by the user and those of projects (every signed-in user
// may read projects). Neither of them: assigned tasks only.
type TaskScope struct {
	TenantID uuid.UUID
	UserID   uuid.UUID
	All      bool
	Team     bool
}

func isUser(id *uuid.UUID, user uuid.UUID) bool { return id != nil && *id == user }

// VisibleTo mirrors the scope of the queries.
func (t *Task) VisibleTo(a TaskActor) bool {
	if t.TenantID != a.TenantID {
		return false
	}
	return a.manages() || isUser(t.AssigneeID, a.UserID) || a.Role == "user" && (t.CreatedBy == a.UserID || t.ProjectID != nil)
}

func (t *Task) EditableBy(a TaskActor) bool { return a.CanCreate() && t.VisibleTo(a) }

func (t *Task) DeletableBy(a TaskActor) bool {
	return t.TenantID == a.TenantID && (a.manages() || a.Role == "user" && t.CreatedBy == a.UserID)
}

// CanSetStatus: a freelancer may only finish the own tasks.
func (t *Task) CanSetStatus(a TaskActor, status string) bool {
	return t.EditableBy(a) || status == TaskDone && t.VisibleTo(a)
}

// Present fills everything that depends on the reader and the current time.
func (t *Task) Present(a TaskActor, now time.Time) *Task {
	t.CanEdit, t.CanDelete = t.EditableBy(a), t.DeletableBy(a)
	t.Overdue = t.Status != TaskDone && t.OverdueAt != nil && !now.Before(*t.OverdueAt)
	t.DueDate, t.DueTime = "", ""
	if t.DueAt != nil {
		t.DueDate = t.DueAt.In(Berlin).Format("2006-01-02")
		if t.OverdueAt != nil && t.DueAt.Equal(*t.OverdueAt) {
			t.DueTime = t.DueAt.In(Berlin).Format("15:04")
		}
	}
	return t
}

// SetDue reads the entered day and time as local time. Without a time the task
// is due on that day and overdue from the following midnight.
func (t *Task) SetDue(date, clock string) error {
	t.DueAt, t.OverdueAt = nil, nil
	if date == "" {
		if clock != "" {
			return ErrTaskDue
		}
		return nil
	}
	day, err := time.ParseInLocation("2006-01-02", date, Berlin)
	if err != nil || day.Year() < 2000 || day.Year() > 2100 {
		return ErrTaskDue
	}
	if clock == "" {
		next := day.AddDate(0, 0, 1)
		t.DueAt, t.OverdueAt = &day, &next
		return nil
	}
	due, err := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, Berlin)
	if err != nil {
		return ErrTaskDue
	}
	t.DueAt, t.OverdueAt = &due, &due
	return nil
}

// HasTime reports whether the deadline names a time of day.
func (t *Task) HasTime() bool {
	return t.DueAt != nil && t.OverdueAt != nil && t.DueAt.Equal(*t.OverdueAt)
}

// Clean trims and checks the fields that do not refer to other records.
func (t *Task) Clean() error {
	t.Title, t.Description = strings.TrimSpace(t.Title), strings.TrimSpace(t.Description)
	if t.Status == "" {
		t.Status = TaskOpen
	}
	if t.Priority == "" {
		t.Priority = TaskPriorityNormal
	}
	switch {
	case t.Title == "" || utf8.RuneCountInString(t.Title) > maxTaskTitle:
		return ErrTaskTitle
	case utf8.RuneCountInString(t.Description) > maxTaskDescription:
		return ErrTaskDescription
	case !ValidTaskStatus(t.Status):
		return ErrTaskStatus
	case t.Priority != "low" && t.Priority != TaskPriorityNormal && t.Priority != "high":
		return ErrTaskPriority
	}
	return nil
}

func ValidTaskStatus(status string) bool {
	return status == TaskOpen || status == TaskInProgress || status == TaskDone
}

// SetStatus records who finished the task; reopening clears it again.
func (t *Task) SetStatus(status string, by uuid.UUID, name string, now time.Time) {
	switch {
	case status != TaskDone:
		t.CompletedBy, t.CompletedByName, t.CompletedAt = nil, "", nil
	case t.CompletedAt == nil:
		t.CompletedBy, t.CompletedByName, t.CompletedAt = &by, name, &now
	}
	t.Status = status
}

// Task list views.
const (
	TaskViewMine    = "mine"    // assigned to me, not finished
	TaskViewOpen    = "open"    // everything not finished
	TaskViewOverdue = "overdue" // not finished and past the deadline
	TaskViewDone    = "done"
)

type TaskFilter struct {
	View       string
	ProjectID  *uuid.UUID
	CustomerID *uuid.UUID
	// From and To (YYYY-MM-DD, both included) keep tasks due in between, for the calendar.
	From, To string
	Search   string
	Page     int
	PerPage  int
}

// TaskNotification is one message waiting for the notification service.
type TaskNotification struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Kind   string
	Task   Task
}

type TaskRepository interface {
	List(ctx context.Context, scope TaskScope, filter TaskFilter) ([]*Task, int64, error)
	Get(ctx context.Context, scope TaskScope, id uuid.UUID) (*Task, error)
	ProjectName(ctx context.Context, tenant, project uuid.UUID) (string, error)
	// Create and Update queue a message for notify in the same transaction.
	Create(ctx context.Context, task *Task, notify *uuid.UUID) error
	// Update succeeds only if the stored revision is still task.Revision.
	Update(ctx context.Context, task *Task, notify *uuid.UUID) error
	Delete(ctx context.Context, tenant, id uuid.UUID) error
}

// TaskOutbox hands out the waiting messages.
type TaskOutbox interface {
	QueueDue(ctx context.Context) error
	Claim(ctx context.Context, limit int) ([]TaskNotification, error)
	MarkSent(ctx context.Context, id uuid.UUID) error
}

// TaskDirectory resolves references to other services for the signed-in user.
type TaskDirectory interface {
	UserNames(ctx context.Context, authorization string) (map[uuid.UUID]string, error)
	CustomerName(ctx context.Context, authorization string, tenant, id uuid.UUID) (string, error)
	EquipmentName(ctx context.Context, authorization string, tenant, id uuid.UUID) (string, error)
}
