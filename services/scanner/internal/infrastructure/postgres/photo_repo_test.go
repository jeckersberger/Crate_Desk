package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type photoFixture struct {
	pool    *pgxpool.Pool
	repo    *PhotoRepo
	event   *domain.ScanEvent
	picture domain.PhotoImage
}

func photoTest(t *testing.T) *photoFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "photos_" + uuid.New().String()[:8]
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, err := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		admin.Close()
		if err != nil {
			t.Error(err)
		}
	})
	if err = database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	equipment, project, allocation := uuid.New(), uuid.New(), uuid.New()
	rating := 2
	event := &domain.ScanEvent{ID: uuid.New(), TenantID: uuid.New(), UserID: uuid.New(), EquipmentID: &equipment, ProjectID: &project, AllocationID: &allocation, Action: domain.ActionCheckin, Quantity: 2, Disposition: "damaged", StockRevision: 4, ConditionRating: &rating, ConditionNotes: "Cracked corner", Timestamp: time.Now().UTC(), SyncedAt: time.Now().UTC()}
	if err = NewScanEventRepo(pool).Create(ctx, event); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	if err = png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	picture, err := application.ValidatePhotoImage(buffer.Bytes(), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	return &photoFixture{pool: pool, repo: NewPhotoRepo(pool), event: event, picture: picture}
}
func photoStatus(t *testing.T, err error, status int) {
	t.Helper()
	var app *apperrors.AppError
	if !errors.As(err, &app) || app.HTTPStatus != status {
		t.Fatalf("wanted %d got %v", status, err)
	}
}
func TestPhotoImmutableReceiptAssociationsAndScopedReads(t *testing.T) {
	f := photoTest(t)
	ctx := context.Background()
	e := f.event
	id := uuid.New()
	first, created, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, id, f.picture)
	if err != nil || !created {
		t.Fatal(err)
	}
	if first.EquipmentID != *e.EquipmentID || first.ProjectID != *e.ProjectID || first.AllocationID == nil || *first.AllocationID != *e.AllocationID || first.ConditionNotes != e.ConditionNotes || !first.OccurredAt.Equal(e.Timestamp) || first.Quantity != 2 || first.SessionID != nil {
		t.Fatal("evidence association not frozen from receipt")
	}
	replay, created, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, id, f.picture)
	if err != nil || created {
		t.Fatal("replay failed", err)
	}
	one, _ := json.Marshal(first)
	two, _ := json.Marshal(replay)
	if !bytes.Equal(one, two) {
		t.Fatal("replay changed metadata")
	}
	changed := f.picture
	changed.Bytes = append(append([]byte{}, changed.Bytes...), 0)
	_, _, err = f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, id, changed)
	photoStatus(t, err, 409)
	_, _, err = f.repo.Put(ctx, e.TenantID, e.UserID, uuid.New(), id, f.picture)
	photoStatus(t, err, 409)
	_, _, err = f.repo.Put(ctx, e.TenantID, uuid.New(), e.ID, id, f.picture)
	photoStatus(t, err, 403)
	_, _, err = f.repo.Put(ctx, uuid.New(), e.UserID, e.ID, id, f.picture)
	photoStatus(t, err, 404)
	_, _, err = f.repo.Put(ctx, e.TenantID, uuid.New(), e.ID, uuid.New(), f.picture)
	photoStatus(t, err, 403)
	metadata, content, err := f.repo.Content(ctx, e.TenantID, e.ID, id)
	if err != nil || metadata.ID != id || !bytes.Equal(content, f.picture.Bytes) {
		t.Fatal("original bytes lost")
	}
	_, _, err = f.repo.Content(ctx, uuid.New(), e.ID, id)
	photoStatus(t, err, 404)
	photos, err := f.repo.ListEvent(ctx, e.TenantID, e.ID)
	if err != nil || len(photos) != 1 {
		t.Fatal(err)
	}
	_, err = f.repo.ListEvent(ctx, uuid.New(), e.ID)
	photoStatus(t, err, 404)
	photos, total, err := f.repo.List(ctx, e.TenantID, domain.PhotoFilter{EquipmentID: e.EquipmentID, ProjectID: e.ProjectID, Page: 1, PerPage: 20})
	if err != nil || total != 1 || len(photos) != 1 {
		t.Fatal("association search wrong", err)
	}
	photos, total, err = f.repo.List(ctx, uuid.New(), domain.PhotoFilter{EquipmentID: e.EquipmentID, Page: 1, PerPage: 20})
	if err != nil || total != 0 || len(photos) != 0 {
		t.Fatal("foreign list leaked")
	}
	if _, err = f.pool.Exec(ctx, `UPDATE return_photos SET original_bytes=$2 WHERE id=$1`, id, []byte{1}); err == nil {
		t.Fatal("immutable evidence mutable in DB")
	}
}
func TestPhotoConcurrentRetriesAndFiveLimit(t *testing.T) {
	f := photoTest(t)
	e := f.event
	ctx := context.Background()
	id := uuid.New()
	var wg sync.WaitGroup
	newCount := make(chan bool, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, created, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, id, f.picture)
			newCount <- created
			errs <- err
		}()
	}
	wg.Wait()
	close(newCount)
	close(errs)
	count := 0
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for created := range newCount {
		if created {
			count++
		}
	}
	if count != 1 {
		t.Fatal("retry inserted duplicate evidence")
	}
	errs = make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, uuid.New(), f.picture)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		} else {
			photoStatus(t, err, 409)
		}
	}
	if accepted != 4 {
		t.Fatal("five-photo cap not serialized", accepted)
	}
	if _, created, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, id, f.picture); err != nil || created {
		t.Fatal("retry after cap failed")
	}
}
func TestPhotoBelongsToIssueAsWellAsReturn(t *testing.T) {
	f := photoTest(t)
	e := f.event
	ctx := context.Background()
	returned, _, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, uuid.New(), f.picture)
	if err != nil || returned.Action != domain.ActionCheckin {
		t.Fatal("return not named", err)
	}
	issue := *e
	issue.ID, issue.Action, issue.Disposition, issue.ConditionRating, issue.ConditionNotes = uuid.New(), domain.ActionCheckout, "", nil, ""
	if err = NewScanEventRepo(f.pool).Create(ctx, &issue); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	photo, created, err := f.repo.Put(ctx, e.TenantID, e.UserID, issue.ID, id, f.picture)
	if err != nil || !created || photo.Action != domain.ActionCheckout || photo.Disposition != "" || photo.ConditionRating != nil {
		t.Fatal("issue photo refused or misnamed", photo, err)
	}
	photos, total, err := f.repo.List(ctx, e.TenantID, domain.PhotoFilter{EquipmentID: e.EquipmentID, Page: 1, PerPage: 20})
	if err != nil || total != 2 || len(photos) != 2 || photos[0].ID != id {
		t.Fatal("issue and return photos not listed together", total, err)
	}
}
func TestPhotoRejectsUnbookedEventsAndRollsBack(t *testing.T) {
	f := photoTest(t)
	e := f.event
	ctx := context.Background()
	for _, state := range []struct {
		action   string
		revision int64
	}{{"checkout", 4}, {"checkin", 0}, {"checkout", 0}, {"inventory_scan", 4}} {
		if _, err := f.pool.Exec(ctx, `UPDATE scan_events SET action=$2,stock_revision=$3 WHERE id=$1`, e.ID, state.action, state.revision); err != nil {
			t.Fatal(err)
		}
		_, _, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, uuid.New(), f.picture)
		photoStatus(t, err, 409)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE scan_events SET action='checkin',stock_revision=4 WHERE id=$1`, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `CREATE FUNCTION photo_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test rollback'; END $$; CREATE TRIGGER photo_fail BEFORE INSERT ON return_photos FOR EACH ROW EXECUTE FUNCTION photo_fail()`); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if _, _, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, id, f.picture); err == nil {
		t.Fatal("failed insertion accepted")
	}
	photos, err := f.repo.ListEvent(ctx, e.TenantID, e.ID)
	if err != nil || len(photos) != 0 {
		t.Fatal("failed insertion leaked")
	}
	if _, err = f.pool.Exec(ctx, `DROP TRIGGER photo_fail ON return_photos`); err != nil {
		t.Fatal(err)
	}
	if _, created, err := f.repo.Put(ctx, e.TenantID, e.UserID, e.ID, id, f.picture); err != nil || !created {
		t.Fatal("retry after rollback failed", err)
	}
}
