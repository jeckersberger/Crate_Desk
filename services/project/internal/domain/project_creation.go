package domain

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

// Origins of a project that was created together with its material.
const (
	CreationCopy  = "copy"
	CreationQuote = "quote"
)

// Reasons why planned material could not be reserved.
const (
	ShortageNotAvailable = "not_available"
	ShortageNotFound     = "not_found"
	ShortageRejected     = "rejected"
)

// PlannedMaterial is one demand of a new project. ID is stable per plan and
// derives the operation IDs, so repeating a transfer never books twice.
type PlannedMaterial struct {
	ID          uuid.UUID `json:"id"`
	EquipmentID uuid.UUID `json:"equipment_id"`
	Quantity    int       `json:"quantity"`
	StartDate   string    `json:"start_date"`
	EndDate     string    `json:"end_date"`
	// Only set when the material is not needed for whole days.
	StartsAt string `json:"starts_at,omitempty"`
	EndsAt   string `json:"ends_at,omitempty"`
}

// SetPeriod describes [from, until) as whole days if it consists of such.
func (m *PlannedMaterial) SetPeriod(from, until time.Time) {
	m.StartDate, m.EndDate = rental.Day(from).Format("2006-01-02"), rental.LastDay(until).Format("2006-01-02")
	m.StartsAt, m.EndsAt = "", ""
	if !rental.Midnight(from) {
		m.StartsAt = from.UTC().Format(time.RFC3339)
	}
	if !rental.Midnight(until) {
		m.EndsAt = until.UTC().Format(time.RFC3339)
	}
}

type PlannedPacklist struct {
	SourceID  uuid.UUID   `json:"source_id"`
	Name      string      `json:"name"`
	Materials []uuid.UUID `json:"materials"`
}

type CreationPlan struct {
	Material  []PlannedMaterial `json:"material"`
	Packlists []PlannedPacklist `json:"packlists"`
	Unmatched []UnmatchedDemand `json:"unmatched"`
}

// UnmatchedDemand is a quote position without a link to the equipment stock.
type UnmatchedDemand struct {
	Description string      `json:"description"`
	Quantity    json.Number `json:"quantity"`
	Unit        string      `json:"unit"`
}

type CreatedReservation struct {
	ReservationID uuid.UUID `json:"reservation_id"`
	EquipmentID   uuid.UUID `json:"equipment_id"`
	Quantity      int       `json:"quantity"`
	StartDate     string    `json:"start_date"`
	EndDate       string    `json:"end_date"`
	StartsAt      string    `json:"starts_at,omitempty"`
	EndsAt        string    `json:"ends_at,omitempty"`
}

// MaterialShortage is demand that is not reserved. ReservationID points to the
// open (pending) reservation, which holds no stock, if one could be recorded.
type MaterialShortage struct {
	ReservationID *uuid.UUID `json:"reservation_id"`
	EquipmentID   uuid.UUID  `json:"equipment_id"`
	EquipmentName string     `json:"equipment_name"`
	Quantity      int        `json:"quantity"`
	StartDate     string     `json:"start_date"`
	EndDate       string     `json:"end_date"`
	StartsAt      string     `json:"starts_at,omitempty"`
	EndsAt        string     `json:"ends_at,omitempty"`
	Available     *int64     `json:"available"`
	Missing       *int64     `json:"missing"`
	Reason        string     `json:"reason"`
	Message       string     `json:"message" translate:"true"`
}

type CreatedPacklist struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Items   int       `json:"items"`
	Skipped int       `json:"skipped"`
}

type CreationResult struct {
	Reservations []CreatedReservation `json:"reservations"`
	Shortages    []MaterialShortage   `json:"shortages"`
	Packlists    []CreatedPacklist    `json:"packlists"`
	Unmatched    []UnmatchedDemand    `json:"unmatched_positions"`
}

type ProjectCreation struct {
	TenantID    uuid.UUID
	Kind        string
	SourceID    uuid.UUID
	ProjectID   uuid.UUID
	RequestHash string
	Plan        CreationPlan
	Result      *CreationResult
	CreatedAt   time.Time
}

// ProjectCreationRepository stores a project together with its frozen plan.
type ProjectCreationRepository interface {
	FindCreation(ctx context.Context, tenant uuid.UUID, kind string, source uuid.UUID) (*ProjectCreation, error)
	// CreateProjectOnce stores the project unless its origin was already used. It
	// returns the stored creation and whether this call created the project.
	CreateProjectOnce(ctx context.Context, project *Project, creation *ProjectCreation) (*ProjectCreation, bool, error)
	// FinishCreation keeps the first complete result and returns it.
	FinishCreation(ctx context.Context, creation *ProjectCreation, result *CreationResult) (*CreationResult, error)
	// WithAllocationLock runs fn while nobody else of the company chooses items
	// for a quote, so two quotes never plan the same free item.
	WithAllocationLock(ctx context.Context, tenant uuid.UUID, fn func(context.Context) error) error
}

// StockForecast is the smallest free quantity within a requested period.
type StockForecast struct {
	EquipmentName string
	Available     int64
}
