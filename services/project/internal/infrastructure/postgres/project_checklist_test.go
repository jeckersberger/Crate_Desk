package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func TestProjectChecklistIsSharedVersionedAndTenantScoped(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx := context.Background()
	list, err := repo.GetChecklist(ctx, p.TenantID, p.ID)
	if err != nil || list.Revision != 0 || len(list.Items) != 0 {
		t.Fatalf("empty checklist: %+v %v", list, err)
	}
	items := []domain.ChecklistItem{{Text: "Kabel geprüft", Done: true}, {Text: "Stromversorgung"}}
	if list, err = repo.SaveChecklist(ctx, p.TenantID, uuid.New(), p.ID, 0, items); err != nil || list.Revision != 1 {
		t.Fatalf("save: %+v %v", list, err)
	}
	if list, err = repo.GetChecklist(ctx, p.TenantID, p.ID); err != nil || list.Revision != 1 || len(list.Items) != 2 || list.Items[0] != items[0] {
		t.Fatalf("reload: %+v %v", list, err)
	}
	if _, err = repo.SaveChecklist(ctx, p.TenantID, uuid.New(), p.ID, 0, nil); !errors.Is(err, domain.ErrChecklistChanged) {
		t.Fatalf("stale save: %v", err)
	}
	foreign := uuid.New()
	if _, err = repo.GetChecklist(ctx, foreign, p.ID); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	if _, err = repo.SaveChecklist(ctx, foreign, uuid.New(), p.ID, 1, items); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("foreign write: %v", err)
	}
}
