package postgres

import (
	"context"
	"errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
	"testing"
)

func TestPostgresProjectServiceFormAndStatusUseSameRule(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx := context.Background()
	svc := application.NewProjectService(repo, nil, nil, zerolog.Nop())
	archived, name := domain.ProjectStatusArchived, "Rejected metadata"
	for _, form := range []bool{true, false} {
		err := repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
			if form {
				_, err := svc.Update(txctx, p.ID, p.TenantID, application.UpdateProjectRequest{Status: &archived, Name: &name})
				return err
			}
			return svc.UpdateStatus(txctx, p.ID, p.TenantID, application.UpdateProjectStatusRequest{Status: archived})
		})
		if !errors.Is(err, domain.ErrInvalidStatusTransition) {
			t.Fatal("active cannot skip to archived", err)
		}
		current, err := repo.GetByID(ctx, p.ID, p.TenantID)
		if err != nil || current.Status != p.Status || current.Name != p.Name || !current.UpdatedAt.Equal(p.UpdatedAt) {
			t.Fatal("rejected transition persisted data", err)
		}
	}
	completed := domain.ProjectStatusCompleted
	if err := repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
		_, err := svc.Update(txctx, p.ID, p.TenantID, application.UpdateProjectRequest{Status: &completed})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateStatus(ctx, p.ID, p.TenantID, application.UpdateProjectStatusRequest{Status: completed}); err != nil {
		t.Fatal("same status retry rejected", err)
	}
	if err := svc.UpdateStatus(ctx, p.ID, p.TenantID, application.UpdateProjectStatusRequest{Status: domain.ProjectStatusActive}); err != nil {
		t.Fatal("explicit completed to active reopen rejected", err)
	}
}
