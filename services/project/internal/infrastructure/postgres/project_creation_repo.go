package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func (r *ProjectRepo) FindCreation(ctx context.Context, tenant uuid.UUID, kind string, source uuid.UUID) (*domain.ProjectCreation, error) {
	c := &domain.ProjectCreation{TenantID: tenant, Kind: kind, SourceID: source}
	var plan, result []byte
	err := r.pool.QueryRow(ctx, `SELECT project_id,request_hash,plan,result,created_at FROM project_creations
		WHERE tenant_id=$1 AND kind=$2 AND source_id=$3`, tenant, kind, source).
		Scan(&c.ProjectID, &c.RequestHash, &plan, &result, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(plan, &c.Plan); err != nil {
		return nil, err
	}
	if result != nil {
		c.Result = &domain.CreationResult{}
		if err := json.Unmarshal(result, c.Result); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (r *ProjectRepo) CreateProjectOnce(ctx context.Context, project *domain.Project, creation *domain.ProjectCreation) (*domain.ProjectCreation, bool, error) {
	plan, err := json.Marshal(creation.Plan)
	if err != nil {
		return nil, false, err
	}
	created := false
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// Concurrent calls for one origin queue here. The second one then finds the
		// stored creation instead of inserting another project.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
			creation.TenantID.String()+creation.Kind+creation.SourceID.String()); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM project_creations WHERE tenant_id=$1 AND kind=$2 AND source_id=$3)`,
			creation.TenantID, creation.Kind, creation.SourceID).Scan(&exists); err != nil || exists {
			return err
		}
		if err := insertProject(ctx, tx, project); err != nil {
			return err
		}
		created = true
		_, err := tx.Exec(ctx, `INSERT INTO project_creations(tenant_id,kind,source_id,project_id,request_hash,plan)
			VALUES($1,$2,$3,$4,$5,$6)`, creation.TenantID, creation.Kind, creation.SourceID, project.ID, creation.RequestHash, plan)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	stored, err := r.FindCreation(ctx, creation.TenantID, creation.Kind, creation.SourceID)
	if err == nil && stored == nil {
		err = apperrors.ErrNotFound
	}
	return stored, created, err
}

func (r *ProjectRepo) FinishCreation(ctx context.Context, creation *domain.ProjectCreation, result *domain.CreationResult) (*domain.CreationResult, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	if _, err := r.pool.Exec(ctx, `UPDATE project_creations SET result=$4
		WHERE tenant_id=$1 AND kind=$2 AND source_id=$3 AND result IS NULL`,
		creation.TenantID, creation.Kind, creation.SourceID, raw); err != nil {
		return nil, err
	}
	stored, err := r.FindCreation(ctx, creation.TenantID, creation.Kind, creation.SourceID)
	if err != nil {
		return nil, err
	}
	if stored == nil || stored.Result == nil {
		return nil, apperrors.ErrNotFound
	}
	return stored.Result, nil
}

// allocationWait is how long a quote waits for the previous one.
const allocationWait = 15 * time.Second

// WithAllocationLock tries again and again instead of queueing in the database,
// so waiting requests do not use up the connections fn needs.
func (r *ProjectRepo) WithAllocationLock(ctx context.Context, tenant uuid.UUID, fn func(context.Context) error) error {
	deadline := time.Now().Add(allocationWait)
	for {
		locked, err := r.tryAllocationLock(ctx, tenant, fn)
		if locked || err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return apperrors.New("ALLOCATION_BUSY", "Gerade wird ein anderes Angebot in ein Projekt übernommen. Bitte gleich noch einmal versuchen.", http.StatusServiceUnavailable)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (r *ProjectRepo) tryAllocationLock(ctx context.Context, tenant uuid.UUID, fn func(context.Context) error) (bool, error) {
	// The work continues after a closed browser tab, so must the lock.
	held := context.WithoutCancel(ctx)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(held)
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('allocation:'||$1,0))`, tenant.String()).Scan(&locked); err != nil || !locked {
		return false, err
	}
	return true, fn(ctx)
}

var _ domain.ProjectCreationRepository = (*ProjectRepo)(nil)
