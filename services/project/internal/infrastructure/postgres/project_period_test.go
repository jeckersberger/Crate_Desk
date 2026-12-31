package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

type periodCore struct {
	requirements []rental.Requirement
	conflicts    []rental.PeriodConflict
}

func (c periodCore) ExecutePeriod(_ context.Context, _ string, command rental.PeriodCommand) (*rental.PeriodResult, error) {
	result := &rental.PeriodResult{OperationID: command.OperationID, ProjectID: command.ProjectID, Accepted: len(c.conflicts) == 0, Conflicts: c.conflicts}
	for _, item := range c.requirements {
		item.StartsAt, item.EndsAt = command.Moves[0].StartsAt, command.Moves[0].EndsAt
		item.Revision++
		result.Requirements = append(result.Requirements, item)
	}
	return result, nil
}

func TestPostgresProjectTimesAndReservationsChangeTogether(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx := context.Background()
	reservations := NewReservationRepo(repo.pool)
	// A row as the previous version wrote it: only dates.
	if _, err := repo.pool.Exec(ctx, `UPDATE projects SET start_date='2026-10-24',end_date='2026-10-25' WHERE id=$1`, p.ID); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if _, err := repo.pool.Exec(ctx, `INSERT INTO reservations(id,tenant_id,project_id,equipment_id,quantity,start_date,end_date,status,rental_requirement_id,rental_revision)
		VALUES ($1,$2,$3,$4,1,'2026-10-24','2026-10-25','confirmed',$1,2)`, id, p.TenantID, p.ID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	old, err := reservations.GetByID(ctx, id, p.TenantID)
	// The clocks go back that night, so the two days last 49 hours.
	if err != nil || old.EndsAt.Sub(old.StartsAt) != 49*time.Hour || !old.StartsAt.Equal(rental.DayStart(old.StartDate)) {
		t.Fatalf("legacy row: %+v %v", old, err)
	}
	service := application.NewProjectService(repo, nil, nil, zerolog.Nop())
	end := "2026-10-25T12:30:00+01:00"
	change := func(core periodCore) error {
		return repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
			before, err := repo.GetByID(txctx, p.ID, p.TenantID)
			if err != nil {
				return err
			}
			after, err := service.Update(txctx, p.ID, p.TenantID, application.UpdateProjectRequest{EndAt: &end})
			if err != nil {
				return err
			}
			_, err = service.ShiftMaterial(txctx, "Bearer x", core, before, after)
			return err
		})
	}
	requirement := rental.Requirement{ID: id, ProjectID: p.ID, Kind: rental.RequirementReservation, Revision: 2}
	if err := change(periodCore{conflicts: []rental.PeriodConflict{{EquipmentName: "Box", Missing: 1}}}); err == nil {
		t.Fatal("conflict accepted")
	}
	if current, err := repo.GetByID(ctx, p.ID, p.TenantID); err != nil || current.EndAt != nil {
		t.Fatalf("a conflict must not save the times: %+v %v", current, err)
	}
	foreign := requirement
	foreign.ID = uuid.New()
	if err := change(periodCore{requirements: []rental.Requirement{requirement, foreign}}); err != nil {
		t.Fatal(err)
	}
	current, err := repo.GetByID(ctx, p.ID, p.TenantID)
	if err != nil || current.EndAt == nil || current.EndAt.UTC().Format(time.RFC3339) != "2026-10-25T11:30:00Z" || current.EndDate.Format(time.DateOnly) != "2026-10-25" || current.StartAt != nil {
		t.Fatalf("times: %+v %v", current, err)
	}
	moved, err := reservations.GetByID(ctx, id, p.TenantID)
	if err != nil || !moved.EndsAt.Equal(*current.EndAt) || moved.RentalRevision != 3 || moved.EndDate.Format(time.DateOnly) != "2026-10-25" {
		t.Fatalf("reservation: %+v %v", moved, err)
	}
	if err := repo.ShiftReservations(ctx, p.ID, p.TenantID, nil); err == nil {
		t.Fatal("shift outside of the project lock")
	}
	overview, err := repo.Overview(ctx, p.TenantID)
	if err != nil || len(overview) != 1 || !overview[0].OccupiedUntil.Equal(*current.EndAt) {
		t.Fatalf("overview: %+v %v", overview, err)
	}
	days := &domain.Project{ID: uuid.New(), TenantID: p.TenantID, Name: "Ganztägig", ProjectNumber: "D-1", Status: domain.ProjectStatusActive, StartDate: current.StartDate, EndDate: current.EndDate}
	if err := repo.Create(ctx, days); err != nil {
		t.Fatal(err)
	}
	if stored, err := repo.GetByID(ctx, days.ID, p.TenantID); err != nil || stored.EndAt != nil || !stored.OccupiedUntil.Equal(rental.DayEnd(*current.EndDate)) {
		t.Fatalf("whole days: %+v %v", stored, err)
	}
	if other, err := repo.GetByID(ctx, days.ID, uuid.New()); err == nil {
		t.Fatalf("foreign tenant reads %+v", other)
	}
}
