package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// ProjectOverview is the short form of a project for reports. Dates are
// calendar days (YYYY-MM-DD) or empty.
type ProjectOverview struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	ProjectNumber string     `json:"project_number"`
	Status        string     `json:"status"`
	CustomerID    *uuid.UUID `json:"customer_id"`
	StartDate     string     `json:"start_date"`
	EndDate       string     `json:"end_date"` // last day including dismantling
	// OccupiedUntil is when the material is due back, the end is excluded.
	OccupiedUntil *time.Time `json:"occupied_until"`
}

// ProjectView groups projects by what is to be done with them.
type ProjectView string

const (
	ProjectViewCurrent ProjectView = "current" // running or coming up
	ProjectViewDue     ProjectView = "due"     // over, but neither closed nor invoiced
	ProjectViewDone    ProjectView = "done"    // invoiced, archived or cancelled
	ProjectViewAll     ProjectView = "all"
)

func (v ProjectView) Valid() bool {
	return v == ProjectViewCurrent || v == ProjectViewDue || v == ProjectViewDone || v == ProjectViewAll
}

// ProjectCounts says how many projects each view holds.
type ProjectCounts struct {
	Current int64 `json:"current"`
	Due     int64 `json:"due"`
	Done    int64 `json:"done"`
	All     int64 `json:"all"`
}

type ProjectOverviewRepository interface {
	Overview(ctx context.Context, tenant uuid.UUID) ([]ProjectOverview, error)
	Counts(ctx context.Context, tenant uuid.UUID) (ProjectCounts, error)
}
