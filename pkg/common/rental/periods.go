package rental

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// PeriodMove shifts everything that is planned for exactly the old period.
// Without an old period it covers material assigned while the project had none.
type PeriodMove struct {
	From     *time.Time `json:"from"`
	Until    *time.Time `json:"until"`
	StartsAt time.Time  `json:"starts_at"`
	EndsAt   time.Time  `json:"ends_at"`
}

// PeriodCommand moves the material of one project to new times, all or nothing.
// The first matching move counts. Material with a period of its own stays.
type PeriodCommand struct {
	OperationID uuid.UUID    `json:"operation_id"`
	ProjectID   uuid.UUID    `json:"project_id"`
	Moves       []PeriodMove `json:"moves"`
}

// PeriodBooking is a booking of another project that is in the way.
type PeriodBooking struct {
	ProjectID uuid.UUID  `json:"project_id"`
	StartsAt  *time.Time `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Quantity  int64      `json:"quantity"`
	Overdue   bool       `json:"overdue"`
}

// PeriodConflict names equipment that is not free in the new period and when.
type PeriodConflict struct {
	EquipmentID   uuid.UUID       `json:"equipment_id"`
	EquipmentName string          `json:"equipment_name"`
	Missing       int64           `json:"missing"`
	From          *time.Time      `json:"from"`
	Until         *time.Time      `json:"until"`
	BufferHours   int             `json:"buffer_hours"`
	Bookings      []PeriodBooking `json:"bookings"`
	// A borrowed device can only be used while the partner lends it.
	LoanPartner string     `json:"loan_partner,omitempty"`
	LoanFrom    *time.Time `json:"loan_from,omitempty"`
	LoanUntil   *time.Time `json:"loan_until,omitempty"`
}

// PeriodResult is either accepted, or lists all conflicts and changed nothing.
type PeriodResult struct {
	OperationID  uuid.UUID        `json:"operation_id"`
	ProjectID    uuid.UUID        `json:"project_id"`
	Accepted     bool             `json:"accepted"`
	Moved        int              `json:"moved"`
	Kept         int              `json:"kept"` // open material with a period of its own
	Requirements []Requirement    `json:"requirements"`
	Conflicts    []PeriodConflict `json:"conflicts"`
	AcceptedAt   time.Time        `json:"accepted_at"`
}

// LateReturn is overdue material of another project that is missing here.
type LateReturn struct {
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name"`
	ProjectID     uuid.UUID `json:"project_id"` // the project that still has it
	Quantity      int64     `json:"quantity"`
	DueAt         time.Time `json:"due_at"`
	NeededAt      time.Time `json:"needed_at"`
}

func (c *Client) ExecutePeriod(ctx context.Context, authorization string, command PeriodCommand) (*PeriodResult, error) {
	var result PeriodResult
	if err := c.requestWithLimit(ctx, http.MethodPost, "/api/v1/rental/period-commands", authorization, command, &result, 8<<20); err != nil {
		return nil, err
	}
	if result.OperationID != command.OperationID || result.OperationID == uuid.Nil || result.ProjectID != command.ProjectID ||
		result.AcceptedAt.IsZero() || result.Accepted == (len(result.Conflicts) > 0) {
		return nil, invalidResponse()
	}
	for _, item := range result.Requirements {
		if item.ProjectID != command.ProjectID || item.ID == uuid.Nil {
			return nil, invalidResponse()
		}
	}
	return &result, nil
}
