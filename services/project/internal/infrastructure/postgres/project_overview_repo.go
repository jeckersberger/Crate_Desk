package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// Overview lists all projects of a tenant in short form, newest first.
func (r *ProjectRepo) Overview(ctx context.Context, tenant uuid.UUID) ([]domain.ProjectOverview, error) {
	rows, err := r.pool.Query(ctx, `SELECT id,name,COALESCE(project_number,''),status,customer_id,
			COALESCE(to_char(start_date,'YYYY-MM-DD'),''),COALESCE(to_char(GREATEST(end_date,teardown_date),'YYYY-MM-DD'),''),
			GREATEST(COALESCE(end_at,(end_date+1)::timestamp AT TIME ZONE 'Europe/Berlin'),COALESCE(teardown_at,(teardown_date+1)::timestamp AT TIME ZONE 'Europe/Berlin'))
		FROM projects WHERE tenant_id=$1 ORDER BY start_date DESC NULLS LAST,created_at DESC,id`, tenant)
	if err != nil {
		return nil, fmt.Errorf("project_repo: overview: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p domain.ProjectOverview, err error) {
		err = row.Scan(&p.ID, &p.Name, &p.ProjectNumber, &p.Status, &p.CustomerID, &p.StartDate, &p.EndDate, &p.OccupiedUntil)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("project_repo: overview: %w", err)
	}
	return list, nil
}

const (
	openProject = `status IN ('inquiry','offer_sent','confirmed','in_preparation','active')`
	// projectOver is true from the day after the last one, dismantling included.
	projectOver = `COALESCE(GREATEST(end_date,teardown_date) < (NOW() AT TIME ZONE 'Europe/Berlin')::date, FALSE)`
)

// projectViews holds condition and order of each view.
var projectViews = map[domain.ProjectView][2]string{
	domain.ProjectViewCurrent: {`(` + openProject + ` AND NOT ` + projectOver + `)`, `COALESCE(LEAST(start_date,setup_date),'infinity'), created_at DESC, id`},
	domain.ProjectViewDue:     {`(status = 'completed' OR ` + openProject + ` AND ` + projectOver + `)`, `end_date DESC NULLS LAST, created_at DESC, id`},
	domain.ProjectViewDone:    {`status IN ('invoiced','archived','cancelled')`, `end_date DESC NULLS LAST, created_at DESC, id`},
	domain.ProjectViewAll:     {`TRUE`, `start_date DESC NULLS LAST, created_at DESC, id`},
}

// Counts returns the number of projects per view.
func (r *ProjectRepo) Counts(ctx context.Context, tenant uuid.UUID) (c domain.ProjectCounts, err error) {
	err = r.pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE `+projectViews[domain.ProjectViewCurrent][0]+`),
			COUNT(*) FILTER (WHERE `+projectViews[domain.ProjectViewDue][0]+`),
			COUNT(*) FILTER (WHERE `+projectViews[domain.ProjectViewDone][0]+`), COUNT(*)
		FROM projects WHERE tenant_id=$1`, tenant).Scan(&c.Current, &c.Due, &c.Done, &c.All)
	if err != nil {
		return c, fmt.Errorf("project_repo: counts: %w", err)
	}
	return c, nil
}

var _ domain.ProjectOverviewRepository = (*ProjectRepo)(nil)
