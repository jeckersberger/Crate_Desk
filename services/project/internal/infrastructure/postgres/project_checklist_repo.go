package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func (r *ProjectRepo) GetChecklist(ctx context.Context, tenant, project uuid.UUID) (*domain.ProjectChecklist, error) {
	return readChecklist(r.pool.QueryRow(ctx, `SELECT COALESCE(c.items,'[]'::jsonb),COALESCE(c.revision,0) FROM projects p
		LEFT JOIN project_checklists c ON c.project_id=p.id AND c.tenant_id=p.tenant_id WHERE p.tenant_id=$1 AND p.id=$2`, tenant, project), project)
}

func (r *ProjectRepo) SaveChecklist(ctx context.Context, tenant, user, project uuid.UUID, expected int64, items []domain.ChecklistItem) (*domain.ProjectChecklist, error) {
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	var result *domain.ProjectChecklist
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		// The project row serializes the first save as well.
		current, err := readChecklist(tx.QueryRow(ctx, `SELECT COALESCE(c.items,'[]'::jsonb),COALESCE(c.revision,0) FROM projects p
			LEFT JOIN project_checklists c ON c.project_id=p.id AND c.tenant_id=p.tenant_id WHERE p.tenant_id=$1 AND p.id=$2 FOR UPDATE OF p`, tenant, project), project)
		if err != nil {
			return err
		}
		if current.Revision != expected {
			return domain.ErrChecklistChanged
		}
		if _, err = tx.Exec(ctx, `INSERT INTO project_checklists(tenant_id,project_id,items,revision,updated_by) VALUES($1,$2,$3,$4,$5)
			ON CONFLICT(project_id) DO UPDATE SET items=EXCLUDED.items,revision=EXCLUDED.revision,updated_by=EXCLUDED.updated_by,updated_at=NOW()
			WHERE project_checklists.tenant_id=EXCLUDED.tenant_id`, tenant, project, raw, expected+1, user); err != nil {
			return err
		}
		result = &domain.ProjectChecklist{ProjectID: project, Items: items, Revision: expected + 1}
		return nil
	})
	return result, err
}

func readChecklist(row pgx.Row, project uuid.UUID) (*domain.ProjectChecklist, error) {
	var raw []byte
	list := domain.ProjectChecklist{ProjectID: project, Items: []domain.ChecklistItem{}}
	if err := row.Scan(&raw, &list.Revision); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProjectNotFound
		}
		return nil, err
	}
	return &list, json.Unmarshal(raw, &list.Items)
}
