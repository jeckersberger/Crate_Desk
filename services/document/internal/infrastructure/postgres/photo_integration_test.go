package postgres

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

func addPhoto(t *testing.T, repo *PhotoRepo, tenant uuid.UUID, ref domain.PhotoReference) *domain.Photo {
	t.Helper()
	photo := &domain.Photo{ID: uuid.New(), TenantID: tenant, PhotoReference: ref, Width: 4, Height: 3}
	if err := repo.Create(context.Background(), photo, domain.PhotoImages{Large: []byte("gross\x00\xff"), Thumbnail: []byte("klein")}); err != nil {
		t.Fatal(err)
	}
	return photo
}

func photoIDs(photos []domain.Photo) (ids []uuid.UUID) {
	for _, p := range photos {
		ids = append(ids, p.ID)
	}
	return
}

func TestPhotoOrderCoversAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	pool := documentPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	repo := NewPhotoRepo(pool)
	tenant, foreign := uuid.New(), uuid.New()
	ref := domain.PhotoReference{ReferenceType: "equipment", ReferenceID: uuid.New()}
	kind := domain.PhotoReference{ReferenceType: "equipment_type", ReferenceID: uuid.New()}
	first, second, third := addPhoto(t, repo, tenant, ref), addPhoto(t, repo, tenant, ref), addPhoto(t, repo, tenant, ref)
	ofType := addPhoto(t, repo, tenant, kind)
	other := addPhoto(t, repo, foreign, ref)

	order := []uuid.UUID{third.ID, first.ID, second.ID}
	photos, err := repo.Reorder(ctx, tenant, ref, order)
	if err != nil || !slices.Equal(photoIDs(photos), order) {
		t.Fatalf("order %v %v", photos, err)
	}
	for _, wrong := range [][]uuid.UUID{order[:2], {third.ID, first.ID, first.ID}, {third.ID, first.ID, second.ID, other.ID}, {third.ID, first.ID, ofType.ID}, nil} {
		if _, err := repo.Reorder(ctx, tenant, ref, wrong); !errors.Is(err, domain.ErrPhotoOrder) {
			t.Fatalf("accepted %v: %v", wrong, err)
		}
	}
	covers, err := repo.Covers(ctx, tenant, []uuid.UUID{ref.ReferenceID, uuid.New()}, []uuid.UUID{kind.ReferenceID})
	if err != nil || len(covers) != 2 || covers[0].PhotoID != third.ID || covers[1].PhotoID != ofType.ID {
		t.Fatalf("covers %+v %v", covers, err)
	}
	if content, err := repo.Image(ctx, tenant, first.ID, false); err != nil || string(content) != "gross\x00\xff" {
		t.Fatalf("large %q %v", content, err)
	}
	if content, err := repo.Image(ctx, tenant, first.ID, true); err != nil || string(content) != "klein" {
		t.Fatalf("thumbnail %q %v", content, err)
	}

	// Nothing of the first company is visible or changeable for the second.
	if _, err := repo.Image(ctx, foreign, first.ID, true); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign image: %v", err)
	}
	if _, err := repo.SetShopVisible(ctx, foreign, first.ID, true); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign flag: %v", err)
	}
	if err := repo.Delete(ctx, foreign, first.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign delete: %v", err)
	}
	if list, err := repo.List(ctx, foreign, ref); err != nil || !slices.Equal(photoIDs(list), []uuid.UUID{other.ID}) {
		t.Fatalf("foreign list %v %v", list, err)
	}

	if p, err := repo.SetShopVisible(ctx, tenant, second.ID, true); err != nil || !p.ShopVisible {
		t.Fatalf("flag %+v %v", p, err)
	}
	// The web shop knows released pictures only.
	if shop, err := repo.ShopPhotos(ctx, tenant, []uuid.UUID{ref.ReferenceID}, []uuid.UUID{kind.ReferenceID}); err != nil || len(shop) != 1 || shop[0].ID != second.ID {
		t.Fatalf("shop photos %+v %v", shop, err)
	}
	if content, err := repo.ShopImage(ctx, tenant, second.ID, true); err != nil || string(content) != "klein" {
		t.Fatalf("shop image %q %v", content, err)
	}
	for _, denied := range [][2]uuid.UUID{{tenant, first.ID}, {foreign, second.ID}, {foreign, other.ID}} {
		if _, err := repo.ShopImage(ctx, denied[0], denied[1], false); !errors.Is(err, apperrors.ErrNotFound) {
			t.Fatalf("hidden shop image %v: %v", denied, err)
		}
	}
	// Without the title picture the next one takes its place.
	if err := repo.Delete(ctx, tenant, third.ID); err != nil {
		t.Fatal(err)
	}
	if covers, err = repo.Covers(ctx, tenant, []uuid.UUID{ref.ReferenceID}, nil); err != nil || len(covers) != 1 || covers[0].PhotoID != first.ID {
		t.Fatalf("covers after delete %+v %v", covers, err)
	}
	list, err := repo.List(ctx, tenant, ref)
	if err != nil || !slices.Equal(photoIDs(list), []uuid.UUID{first.ID, second.ID}) || list[0].ShopVisible || !list[1].ShopVisible {
		t.Fatalf("list after delete %+v %v", list, err)
	}
}

func TestPhotoLimitHoldsForParallelUploads(t *testing.T) {
	ctx := context.Background()
	pool := documentPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	repo := NewPhotoRepo(pool)
	tenant, ref := uuid.New(), domain.PhotoReference{ReferenceType: "equipment", ReferenceID: uuid.New()}
	var wait sync.WaitGroup
	results := make(chan error, domain.MaxPhotosPerReference+5)
	for range cap(results) {
		wait.Go(func() {
			results <- repo.Create(ctx, &domain.Photo{ID: uuid.New(), TenantID: tenant, PhotoReference: ref, Width: 1, Height: 1}, domain.PhotoImages{Large: []byte("x"), Thumbnail: []byte("x")})
		})
	}
	wait.Wait()
	close(results)
	rejected := 0
	for err := range results {
		if errors.Is(err, domain.ErrPhotoLimit) {
			rejected++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if list, err := repo.List(ctx, tenant, ref); err != nil || len(list) != domain.MaxPhotosPerReference || rejected != 5 {
		t.Fatalf("%d stored, %d rejected, %v", len(list), rejected, err)
	}
}
