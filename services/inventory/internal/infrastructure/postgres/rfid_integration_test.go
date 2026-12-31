package postgres

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func rfidCommand(action, tag string, revision int64) rfid.Command {
	c := rfid.Command{OperationID: uuid.New(), Action: action, ExpectedRevision: &revision, Reason: " verified assignment "}
	if action == rfid.Bind {
		c.RFIDTag = &tag
	}
	return c
}

func TestValidateRFIDCommandReasonByteLimit(t *testing.T) {
	c := rfidCommand(rfid.Bind, "AA", 0)
	c.Reason = strings.Repeat("é", 1000)
	if _, err := ValidateRFIDCommand(c); err != nil {
		t.Fatalf("exactly 2000 bytes rejected: %v", err)
	}
	c.Reason += "é"
	if _, err := ValidateRFIDCommand(c); !apperrors.Is(err, apperrors.ErrBadRequest) {
		t.Fatalf("overlong UTF-8 reason accepted: %v", err)
	}
}

func TestRFIDCASReplayActorAndAudit(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	initial, err := f.repo.RFID(ctx, f.tenant, f.equipment)
	if err != nil || initial.RFIDRevision != 0 || initial.RFIDTag != nil {
		t.Fatalf("initial snapshot %+v %v", initial, err)
	}
	_, err = f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, rfidCommand(rfid.Unbind, "", 0))
	requireConflict(t, err)
	c := rfidCommand(rfid.Bind, " a1b2 ", 0)
	first, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, c)
	if err != nil || first.After.RFIDRevision != 1 || first.After.RFIDTag == nil || *first.After.RFIDTag != "A1B2" || first.Before.RFIDTag != nil || first.Reason != "verified assignment" {
		t.Fatalf("bind %+v %v", first, err)
	}
	if _, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, rfidCommand(rfid.Bind, "A1B2", 1)); err == nil {
		t.Fatal("same-tag no-op accepted")
	} else {
		requireConflict(t, err)
	}
	if _, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, rfidCommand(rfid.Unbind, "", 0)); err == nil {
		t.Fatal("stale revision accepted")
	} else {
		requireConflict(t, err)
	}
	unbind := rfidCommand(rfid.Unbind, "", 1)
	second, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, unbind)
	if err != nil || second.After.RFIDRevision != 2 || second.After.RFIDTag != nil {
		t.Fatalf("unbind %+v %v", second, err)
	}
	replayed, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, c)
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(replayed)
	if err != nil || string(a) != string(b) {
		t.Fatalf("receipt not frozen %s %s %v", a, b, err)
	}
	changed := c
	changed.Reason = "different"
	_, err = f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, changed)
	requireConflict(t, err)
	changed = c
	tag := "A1B2"
	changed.RFIDTag = &tag
	_, err = f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, changed)
	requireConflict(t, err)
	_, err = f.repo.ExecuteRFID(ctx, f.tenant, uuid.New(), f.equipment, c)
	requireConflict(t, err)
	_, err = f.repo.RFID(ctx, uuid.New(), f.equipment)
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign read %v", err)
	}
	_, err = f.repo.ExecuteRFID(ctx, uuid.New(), f.actor, f.equipment, rfidCommand(rfid.Bind, "AA", 0))
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign mutation %v", err)
	}
	var operations, history, outbox int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM rental_operations WHERE tenant_id=$1`, f.tenant).Scan(&operations); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM equipment_history WHERE tenant_id=$1 AND action LIKE 'rfid.%'`, f.tenant).Scan(&history); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM rental_outbox WHERE tenant_id=$1 AND event_type LIKE 'rfid.%'`, f.tenant).Scan(&outbox); err != nil {
		t.Fatal(err)
	}
	if operations != 2 || history != 2 || outbox != 2 {
		t.Fatalf("audit counts %d %d %d", operations, history, outbox)
	}
	var stockRevision int64
	var available, blocked int
	if err := f.pool.QueryRow(ctx, `SELECT stock_revision,quantity_available,quantity_blocked FROM equipment WHERE id=$1`, f.equipment).Scan(&stockRevision, &available, &blocked); err != nil {
		t.Fatal(err)
	}
	if stockRevision != 0 || available != 1 || blocked != 0 {
		t.Fatalf("RFID command altered stock: rev=%d available=%d blocked=%d", stockRevision, available, blocked)
	}
}

func TestRFIDCanonicalCollisionAndConcurrentBind(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	other := uuid.New()
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'Second','available','operational',1,1,true)`, other, f.tenant); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, id := range []uuid.UUID{f.equipment, other} {
		wg.Add(1)
		go func(id uuid.UUID) {
			defer wg.Done()
			_, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, id, rfidCommand(rfid.Bind, " 0a0b ", 0))
			errs <- err
		}(id)
	}
	wg.Wait()
	close(errs)
	success, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			success++
		} else {
			requireConflict(t, err)
			conflicts++
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("parallel outcomes %d %d", success, conflicts)
	}
	match, err := NewEquipmentRepo(f.pool).GetByRFID(ctx, f.tenant, " 0A0b ")
	if err != nil || match == nil {
		t.Fatalf("canonical lookup %v", err)
	}
	_, err = f.repo.ExecuteRFID(ctx, f.tenant, f.actor, uuid.New(), rfidCommand(rfid.Bind, "FF", 0))
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing item %v", err)
	}
}

func TestRFIDOutboxFailureRollsBackMappingAndReceipt(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	_, err := f.pool.Exec(ctx, `CREATE FUNCTION reject_rfid_outbox() RETURNS TRIGGER AS $$ BEGIN IF NEW.event_type LIKE 'rfid.%' THEN RAISE EXCEPTION 'test outbox failure'; END IF; RETURN NEW; END; $$ LANGUAGE plpgsql; CREATE TRIGGER reject_rfid_outbox BEFORE INSERT ON rental_outbox FOR EACH ROW EXECUTE FUNCTION reject_rfid_outbox()`)
	if err != nil {
		t.Fatal(err)
	}
	c := rfidCommand(rfid.Bind, "AABB", 0)
	if _, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, c); err == nil {
		t.Fatal("expected injected failure")
	}
	s, err := f.repo.RFID(ctx, f.tenant, f.equipment)
	if err != nil || s.RFIDRevision != 0 || s.RFIDTag != nil {
		t.Fatalf("partial mutation %+v %v", s, err)
	}
	for _, table := range []string{"rental_operations", "equipment_history", "rental_outbox"} {
		var count int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id=$1`, f.tenant).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s rows %d %v", table, count, err)
		}
	}
	if _, err := f.pool.Exec(ctx, `DROP TRIGGER reject_rfid_outbox ON rental_outbox`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, c); err != nil {
		t.Fatalf("retry after rollback %v", err)
	}
}

func TestRFIDLegacyRawTagCanBeReadAndUnbound(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	legacy := " old-tag "
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET rfid_tag=$3 WHERE tenant_id=$1 AND id=$2`, f.tenant, f.equipment, legacy); err != nil {
		t.Fatal(err)
	}
	before, err := f.repo.RFID(ctx, f.tenant, f.equipment)
	if err != nil || before.RFIDRevision != 1 || before.RFIDTag == nil || *before.RFIDTag != legacy {
		t.Fatalf("raw legacy snapshot %+v %v", before, err)
	}
	result, err := f.repo.ExecuteRFID(ctx, f.tenant, f.actor, f.equipment, rfidCommand(rfid.Unbind, "", 1))
	if err != nil || result.Before.RFIDTag == nil || *result.Before.RFIDTag != legacy || result.After.RFIDTag != nil || result.After.RFIDRevision != 2 {
		t.Fatalf("legacy unbind %+v %v", result, err)
	}
}

func TestRFIDGenericEquipmentUpdatePreservesLegacyEmptyTag(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET rfid_tag='' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	repo := NewEquipmentRepo(f.pool)
	e, err := repo.GetByID(ctx, f.equipment, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	e.Name = "Updated name"
	if err := repo.Update(ctx, e); err != nil {
		t.Fatal(err)
	}
	var tag string
	var revision int64
	if err := f.pool.QueryRow(ctx, `SELECT rfid_tag,rfid_revision FROM equipment WHERE id=$1`, f.equipment).Scan(&tag, &revision); err != nil {
		t.Fatal(err)
	}
	if tag != "" || revision != 1 {
		t.Fatalf("generic update rewrote historical tag %q revision %d", tag, revision)
	}
}

func TestRFIDMigrationRejectsCanonicalDuplicatesWithoutRewritingRows(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "rfid_preflight_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migrationsDir := filepath.Join("..", "..", "..", "migrations")
	legacyDir := t.TempDir()
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		version, err := strconv.Atoi(strings.SplitN(entry.Name(), "_", 2)[0])
		if !strings.HasSuffix(entry.Name(), ".sql") || err != nil || version >= 12 {
			continue
		}
		content, err := os.ReadFile(filepath.Join(migrationsDir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(legacyDir, entry.Name()), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(ctx, pool, legacyDir); err != nil {
		t.Fatal(err)
	}
	tenant, first, second := uuid.New(), uuid.New(), uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,rfid_tag,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'First','aabb','available','operational',1,1,true),($3,$2,'Second',' AABB ','available','operational',1,1,true)`, first, tenant, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.RunMigrations(ctx, pool, migrationsDir); err == nil || !strings.Contains(err.Error(), "Existing canonical RFID duplicates") {
		t.Fatalf("migration accepted duplicates: %v", err)
	}
	var revisionColumn bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=$1 AND table_name='equipment' AND column_name='rfid_revision')`, schema).Scan(&revisionColumn); err != nil {
		t.Fatal(err)
	}
	if revisionColumn {
		t.Fatal("failed migration left partial schema")
	}
	var rawFirst, rawSecond string
	if err := pool.QueryRow(ctx, `SELECT rfid_tag FROM equipment WHERE id=$1`, first).Scan(&rawFirst); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT rfid_tag FROM equipment WHERE id=$1`, second).Scan(&rawSecond); err != nil {
		t.Fatal(err)
	}
	if rawFirst != "aabb" || rawSecond != " AABB " {
		t.Fatalf("migration rewrote rows %q %q", rawFirst, rawSecond)
	}
}

func TestRFIDResolveCandidatesTypedAndAmbiguous(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	other, third := uuid.New(), uuid.New()
	_, err := f.pool.Exec(ctx, `UPDATE equipment SET barcode='AABB',serial_number='SER-1' WHERE id=$1`, f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,rfid_tag,serial_number,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'RFID',' aabb ','SER-2','available','operational',1,1,true),($3,$2,'Serial duplicate',NULL,'SER-1','available','operational',1,1,true)`, other, f.tenant, third)
	if err != nil {
		t.Fatal(err)
	}
	repo := NewEquipmentRepo(f.pool)
	for _, tc := range []struct {
		kind, identifier string
		want             int
	}{{"", "AABB", 2}, {"rfid", "AABB", 1}, {"barcode", "AABB", 1}, {"serial", "SER-1", 2}, {"", "SER-1", 2}, {"rfid", "SER-1", 0}} {
		ids, err := repo.ResolveCandidates(ctx, f.tenant, tc.identifier, tc.kind, nil)
		if err != nil || len(ids) != tc.want {
			t.Fatalf("%s %s: %v %v", tc.kind, tc.identifier, ids, err)
		}
	}
	legacy, err := repo.GetByRFID(ctx, f.tenant, "AAbb")
	if err != nil || legacy.ID != other {
		t.Fatalf("legacy lookup %+v %v", legacy, err)
	}
	if err := repo.AssignRFID(ctx, f.equipment, f.tenant, "FFFF"); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("legacy repo bypass %v", err)
	}
	if err := repo.Create(ctx, &domain.Equipment{ID: uuid.New(), TenantID: f.tenant, RFIDTag: "FFFF"}); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("create repo bypass %v", err)
	}
	if _, err := repo.ResolveCandidates(ctx, f.tenant, "AABB", "wrong", nil); !apperrors.Is(err, apperrors.ErrBadRequest) {
		t.Fatalf("invalid kind %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET serial_number='AABB' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	ids, err := repo.ResolveCandidates(ctx, f.tenant, "AABB", "", nil)
	if err != nil || len(ids) != 2 {
		t.Fatalf("same equipment in two namespaces counted twice: %v %v", ids, err)
	}
}
