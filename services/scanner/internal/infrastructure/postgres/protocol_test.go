package postgres

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"sync"
	"testing"
	"time"
)

func protocolCommand(f *photoFixture) domain.FinalizeSession {
	return domain.FinalizeSession{SessionType: "checkin", ProjectID: *f.event.ProjectID, EventIDs: []uuid.UUID{f.event.ID}}
}
func TestProtocolFrozenManifestLiveAnnexAndRetry(t *testing.T) {
	f := photoTest(t)
	ctx := context.Background()
	repo := NewSessionRepo(f.pool)
	id := uuid.New()
	signature := base64.StdEncoding.EncodeToString(f.picture.Bytes)
	c := protocolCommand(f)
	c.SignatureData = &signature
	original, _ := json.Marshal(f.event)
	result, created, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c)
	if err != nil || !created {
		t.Fatal(err)
	}
	if result.Session.ItemsCount != 2 || result.FinalizedAt == nil || result.ManifestJSON == nil || result.SHA256 == nil || protocolHash([]byte(*result.ManifestJSON)) != *result.SHA256 {
		t.Fatal("invalid frozen proof")
	}
	if len(result.Events) != 1 || result.Events[0].SessionID != nil {
		t.Fatal("original receipt rewritten")
	}
	raw, _ := json.Marshal(result)
	again, created, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c)
	replay, _ := json.Marshal(again)
	if err != nil || created || !bytes.Equal(raw, replay) {
		t.Fatal("retry changed protocol", err)
	}
	if _, _, err = f.repo.Put(ctx, f.event.TenantID, f.event.UserID, f.event.ID, uuid.New(), f.picture); err != nil {
		t.Fatal(err)
	}
	detail, err := repo.Protocol(ctx, f.event.TenantID, id)
	if err != nil || len(detail.Photos) != 1 || *detail.ManifestJSON != *result.ManifestJSON || *detail.SHA256 != *result.SHA256 {
		t.Fatal("live annex rewrote frozen proof", err)
	}
	again, _, err = repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c)
	if err != nil || len(again.Photos) != 0 {
		t.Fatal("retry annex not frozen")
	}
	persisted, err := scanScanEvent(f.pool.QueryRow(ctx, `SELECT `+scanEventColumns+` FROM scan_events WHERE id=$1`, f.event.ID))
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(persisted)
	if !bytes.Equal(original, after) {
		t.Fatal("scan receipt mutation")
	}
	summaries, total, err := repo.ListSessions(ctx, f.event.TenantID, domain.SessionFilter{ProjectID: *f.event.ProjectID, Page: 1, PerPage: 20})
	if err != nil || total != 1 || len(summaries) != 1 || summaries[0].EventCount != 1 || summaries[0].PhotoCount != 1 || !summaries[0].HasSignature {
		t.Fatal("summary evidence counts wrong", err)
	}
	c.SignatureData = nil
	_, _, err = repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c)
	photoStatus(t, err, 409)
	_, err = repo.Protocol(ctx, uuid.New(), id)
	photoStatus(t, err, 404)
}
func TestProtocolCompetingSessionsAndAtomicRollback(t *testing.T) {
	f := photoTest(t)
	repo := NewSessionRepo(f.pool)
	ctx := context.Background()
	c := protocolCommand(f)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, uuid.New(), c)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else {
			photoStatus(t, err, 409)
		}
	}
	if success != 1 {
		t.Fatal("event joined two finalized sessions")
	}
	var sessions int
	if err := f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM scan_sessions`).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatal("losing finalization left partial session")
	}
	// All associations and session creation roll back if any item is invalid.
	other := *f.event
	other.ID = uuid.New()
	if err := NewScanEventRepo(f.pool).Create(ctx, &other); err != nil {
		t.Fatal(err)
	}
	c.EventIDs = []uuid.UUID{other.ID, uuid.New()}
	id := uuid.New()
	_, _, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c)
	photoStatus(t, err, 404)
	if _, err = repo.GetByID(ctx, id, f.event.TenantID); err == nil {
		t.Fatal("invalid batch created session")
	}
	c.EventIDs = []uuid.UUID{other.ID}
	if _, err = f.pool.Exec(ctx, `CREATE FUNCTION fail_protocol() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test rollback'; END $$; CREATE TRIGGER fail_protocol BEFORE INSERT ON scan_session_events FOR EACH ROW EXECUTE FUNCTION fail_protocol()`); err != nil {
		t.Fatal(err)
	}
	if _, _, err = repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c); err == nil {
		t.Fatal("failed write accepted")
	}
	if _, err = f.pool.Exec(ctx, `DROP TRIGGER fail_protocol ON scan_session_events`); err != nil {
		t.Fatal(err)
	}
	if _, created, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c); err != nil || !created {
		t.Fatal("rollback could not retry", err)
	}
}

func TestProtocolConcurrentSameIDPreservesOrderAndQuantity(t *testing.T) {
	f := photoTest(t)
	ctx := context.Background()
	repo := NewSessionRepo(f.pool)
	second := *f.event
	second.ID = uuid.New()
	second.Quantity = 3
	if err := NewScanEventRepo(f.pool).Create(ctx, &second); err != nil {
		t.Fatal(err)
	}
	c := protocolCommand(f)
	c.EventIDs = []uuid.UUID{second.ID, f.event.ID}
	id := uuid.New()
	type outcome struct {
		receipt *domain.SessionProtocol
		created bool
		err     error
	}
	results := make(chan outcome, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipt, created, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, id, c)
			results <- outcome{receipt, created, err}
		}()
	}
	wg.Wait()
	close(results)
	var baseline []byte
	newCount := 0
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.created {
			newCount++
		}
		if result.receipt.Session.ItemsCount != 5 || result.receipt.Events[0].ID != second.ID || result.receipt.Events[1].ID != f.event.ID {
			t.Fatal("approved order/quantity changed")
		}
		raw, _ := json.Marshal(result.receipt)
		if baseline == nil {
			baseline = raw
		} else if !bytes.Equal(baseline, raw) {
			t.Fatal("concurrent receipt differs")
		}
	}
	if newCount != 1 {
		t.Fatal("multiple first acceptance receipts")
	}
}
func TestProtocolLegacyRepairAndFirstSignatureImmutable(t *testing.T) {
	f := photoTest(t)
	ctx := context.Background()
	repo := NewSessionRepo(f.pool)
	s := &domain.ScanSession{ID: uuid.New(), TenantID: f.event.TenantID, StartedBy: f.event.UserID, SessionType: "checkin", ProjectID: f.event.ProjectID, StartedAt: time.Now().UTC(), Status: "active"}
	if err := repo.Create(ctx, s); err != nil {
		t.Fatal(err)
	}
	legacy, err := repo.Protocol(ctx, s.TenantID, s.ID)
	if err != nil || legacy.FinalizedAt != nil || legacy.SHA256 != nil || legacy.ManifestJSON != nil || legacy.Events == nil || len(legacy.Events) != 0 {
		t.Fatal("legacy protocol invented evidence")
	}
	signature := base64.StdEncoding.EncodeToString(f.picture.Bytes)
	if err = repo.UpdateSignature(ctx, s.ID, s.TenantID, signature); err != nil {
		t.Fatal(err)
	}
	if err = repo.UpdateSignature(ctx, s.ID, s.TenantID, signature); err != nil {
		t.Fatal("same signature retry failed", err)
	}
	other := base64.StdEncoding.EncodeToString(append(append([]byte{}, f.picture.Bytes...), 1))
	photoStatus(t, repo.UpdateSignature(ctx, s.ID, s.TenantID, other), 409)
	if err = repo.End(ctx, s.ID, s.TenantID); err != nil {
		t.Fatal(err)
	}
	ended, err := repo.GetByID(ctx, s.ID, s.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.UpdateSignature(ctx, s.ID, s.TenantID, signature); err != nil {
		t.Fatal("completed identical retry failed")
	}
	photoStatus(t, repo.UpdateSignature(ctx, s.ID, s.TenantID, other), 409)
	c := protocolCommand(f)
	finalized, _, err := repo.Finalize(ctx, s.TenantID, s.StartedBy, s.ID, c)
	if err != nil || !finalized.Session.EndedAt.Equal(*ended.EndedAt) || finalized.Session.SignatureData != signature {
		t.Fatal("legacy repair rewrote completion/signature", err)
	}
	if _, err = f.pool.Exec(ctx, `UPDATE scan_sessions SET items_count=99 WHERE id=$1`, s.ID); err == nil {
		t.Fatal("finalized protocol mutable")
	}
	empty := *s
	empty.ID = uuid.New()
	if err = repo.Create(ctx, &empty); err != nil {
		t.Fatal(err)
	}
	if err = repo.End(ctx, empty.ID, empty.TenantID); err != nil {
		t.Fatal(err)
	}
	photoStatus(t, repo.UpdateSignature(ctx, empty.ID, empty.TenantID, signature), 409)
}
func TestProtocolRejectsMixedEvidenceAndMalformedSignatures(t *testing.T) {
	f := photoTest(t)
	repo := NewSessionRepo(f.pool)
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		mutate func(*domain.ScanEvent)
		status int
	}{{"actor", func(e *domain.ScanEvent) { e.UserID = uuid.New() }, 403}, {"tenant", func(e *domain.ScanEvent) { e.TenantID = uuid.New() }, 404}, {"project", func(e *domain.ScanEvent) { id := uuid.New(); e.ProjectID = &id }, 409}, {"type", func(e *domain.ScanEvent) { e.Action = "checkout" }, 409}, {"unproven", func(e *domain.ScanEvent) { e.StockRevision = 0 }, 409}} {
		t.Run(tc.name, func(t *testing.T) {
			other := *f.event
			other.ID = uuid.New()
			tc.mutate(&other)
			if err := NewScanEventRepo(f.pool).Create(ctx, &other); err != nil {
				t.Fatal(err)
			}
			c := protocolCommand(f)
			c.EventIDs = append(c.EventIDs, other.ID)
			_, _, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, uuid.New(), c)
			photoStatus(t, err, tc.status)
		})
	}
	for _, signature := range []string{"", "not base64", "data:image/png;base64," + base64.StdEncoding.EncodeToString(f.picture.Bytes), base64.StdEncoding.EncodeToString([]byte("not PNG")), base64.StdEncoding.EncodeToString(f.picture.Bytes) + "\n"} {
		c := protocolCommand(f)
		c.SignatureData = &signature
		_, _, err := repo.Finalize(ctx, f.event.TenantID, f.event.UserID, uuid.New(), c)
		photoStatus(t, err, 400)
	}
}
