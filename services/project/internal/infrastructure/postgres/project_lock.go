package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type projectDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}
type projectTxKey struct{}
type projectTx struct {
	repo      *ProjectRepo
	tx        pgx.Tx
	projectID uuid.UUID
	tenantID  uuid.UUID
}

func (r *ProjectRepo) db(ctx context.Context) projectDB {
	if bound, ok := ctx.Value(projectTxKey{}).(projectTx); ok && bound.repo == r {
		return bound.tx
	}
	return r.pool
}

// WithProjectLock holds an actual PostgreSQL row lock through the remote gate
// acceptance and local write. Ordinary HTTP GETs use their own context and see
// committed data without waiting on this row lock (required by core callbacks).
func (r *ProjectRepo) WithProjectLock(ctx context.Context, id, tenant uuid.UUID, fn func(context.Context) error) error {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var locked uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM projects WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenant).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		return err
	}
	if err := fn(context.WithValue(ctx, projectTxKey{}, projectTx{repo: r, tx: tx, projectID: id, tenantID: tenant})); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

var _ domain.ProjectLocker = (*ProjectRepo)(nil)

// RequireLegacyMaterialReconciled runs only under the already tenant-scoped
// project lock. Lock packlist parents too: their item FKs do not lock projects.
func (r *ProjectRepo) RequireLegacyMaterialReconciled(ctx context.Context, id, tenant uuid.UUID) error {
	bound, ok := ctx.Value(projectTxKey{}).(projectTx)
	if !ok || bound.repo != r || bound.projectID != id || bound.tenantID != tenant {
		return apperrors.New("PROJECT_LOCK_REQUIRED", "Projekt konnte nicht geprüft werden. Bitte erneut versuchen.", 503)
	}
	if _, err := bound.tx.Exec(ctx, `SELECT id FROM packlists WHERE project_id=$1 ORDER BY id FOR UPDATE`, id); err != nil {
		return err
	}
	var exists bool
	// Parent ownership was checked by WithProjectLock. Include every linked child,
	// even inconsistent legacy tenant metadata, because deletion cascades to all.
	err := bound.tx.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM project_equipment WHERE project_id=$1)
		OR EXISTS(SELECT 1 FROM reservations WHERE project_id=$1 AND rental_requirement_id IS NULL)
		OR EXISTS(SELECT 1 FROM packlist_items pi JOIN packlists pl ON pl.id=pi.packlist_id WHERE pl.project_id=$1 AND pi.allocation_id IS NULL)`, id).Scan(&exists)
	if err != nil {
		return err
	}
	if exists {
		return apperrors.Wrap(apperrors.ErrConflict, "Alte Materialzuweisungen, Reservierungen oder Packlistenpositionen müssen vor dem Abschließen oder Löschen dieses Projekts abgeglichen werden.")
	}
	return nil
}

var _ domain.LegacyMaterialGuard = (*ProjectRepo)(nil)

func (r *ProjectRepo) RequireReservationHistoryPreserved(ctx context.Context, id, tenant uuid.UUID) error {
	bound, ok := ctx.Value(projectTxKey{}).(projectTx)
	if !ok || bound.repo != r || bound.projectID != id || bound.tenantID != tenant {
		return apperrors.New("PROJECT_LOCK_REQUIRED", "Projekt konnte nicht geprüft werden", 503)
	}
	var exists bool
	if err := bound.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM reservations WHERE project_id=$1) OR EXISTS(SELECT 1 FROM reservation_rental_operations WHERE tenant_id=$2 AND command->>'project_id'=$1::text)
	OR EXISTS(SELECT 1 FROM packlist_items pi JOIN packlists pl ON pl.id=pi.packlist_id WHERE pl.project_id=$1)
	OR EXISTS(SELECT 1 FROM packlist_operations WHERE project_id=$1 AND tenant_id=$2 AND operation->>'Action' NOT IN ('create_header','header_status'))`, id, tenant).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return apperrors.Wrap(apperrors.ErrConflict, "Projekt mit Material- oder Reservierungshistorie archivieren statt löschen")
	}
	return nil
}
