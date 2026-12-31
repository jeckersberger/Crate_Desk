package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

func TestDocumentLifecycleAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	pool := documentPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	repo := NewDocumentRepo(pool)
	tenant, foreign := uuid.New(), uuid.New()
	create := func(owner uuid.UUID, number string) (*domain.Document, error) {
		doc := &domain.Document{ID: uuid.New(), TenantID: owner, DocumentNumber: number, Type: "contract", Title: "Vertrag", Status: domain.StatusDraft}
		return doc, repo.Create(ctx, doc)
	}
	doc, err := create(tenant, "V-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := create(tenant, "V-1"); !errors.Is(err, domain.ErrDocumentNumberTaken) {
		t.Fatalf("duplicate number: %v", err)
	}
	if _, err := create(foreign, "V-1"); err != nil {
		t.Fatalf("other tenants may use the same number: %v", err)
	}
	doc.Title = "Neuer Titel"
	if err := repo.UpdateDraft(ctx, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetByID(ctx, doc.ID, foreign); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	if _, err := repo.ChangeStatus(ctx, doc.ID, foreign, "draft", "generated"); !errors.Is(err, domain.ErrDocumentChanged) {
		t.Fatalf("foreign status change: %v", err)
	}
	changed, err := repo.ChangeStatus(ctx, doc.ID, tenant, "draft", "generated")
	if err != nil || changed.Status != "generated" || changed.Title != "Neuer Titel" {
		t.Fatalf("status change: %+v %v", changed, err)
	}
	if _, err := repo.ChangeStatus(ctx, doc.ID, tenant, "draft", "archived"); !errors.Is(err, domain.ErrDocumentChanged) {
		t.Fatalf("stale status change: %v", err)
	}
	if err := repo.UpdateDraft(ctx, doc); !errors.Is(err, domain.ErrDocumentNotEditable) {
		t.Fatalf("finished documents must not change: %v", err)
	}
}
