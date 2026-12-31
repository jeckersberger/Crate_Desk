package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

func caseGroupFixture(f *photoFixture) (*rental.CaseDispatchReceipt, []*domain.ScanEvent) {
	op, dispatch, caseID := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	r := &rental.CaseDispatchReceipt{OperationID: op, TenantID: f.event.TenantID, ActorID: f.event.UserID, Action: "checkout", AcceptedAt: now, SHA256: strings.Repeat("a", 64), Dispatch: &rental.CaseDispatch{ID: dispatch, CaseID: caseID, ProjectID: *f.event.ProjectID}}
	events := []*domain.ScanEvent{}
	for i := 0; i < 2; i++ {
		equipment, allocation := uuid.New(), uuid.New()
		ref := &domain.CaseReference{DispatchID: dispatch, CaseID: caseID, OperationID: op, ReceiptSHA256: r.SHA256, PolicyRevision: 3}
		event := &domain.ScanEvent{ID: uuid.NewSHA1(op, []byte("case-movement:"+equipment.String())), TenantID: r.TenantID, UserID: r.ActorID, EquipmentID: &equipment, ProjectID: f.event.ProjectID, AllocationID: &allocation, Action: "checkout", Quantity: i + 1, StockRevision: 5, Timestamp: now, SyncedAt: now, SourceUnassigned: true, CaseReference: ref}
		events = append(events, event)
	}
	return r, events
}

func TestCaseGroupAtomicRecoveryAndImmutableNormalizedEvidence(t *testing.T) {
	f := photoTest(t)
	r, input := caseGroupFixture(f)
	repo := NewScanEventRepo(f.pool)
	ctx := context.Background()
	// Fail after the first event has been inserted: neither events nor receipt
	// may survive. A retry must recover all lines with the exact same IDs.
	if _, err := f.pool.Exec(ctx, `CREATE FUNCTION fail_case_group() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF EXISTS(SELECT 1 FROM scan_events WHERE case_reference IS NOT NULL) THEN RAISE EXCEPTION 'test second line failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_case_group BEFORE INSERT ON scan_events FOR EACH ROW EXECUTE FUNCTION fail_case_group()`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RecordCaseDispatch(ctx, r, input); err == nil {
		t.Fatal("partial group accepted")
	}
	var count int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM scan_events WHERE case_reference IS NOT NULL)+(SELECT count(*) FROM scan_case_receipts)+(SELECT count(*) FROM scan_case_events)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial transaction escaped", count, err)
	}
	if _, err := f.pool.Exec(ctx, `DROP TRIGGER fail_case_group ON scan_events`); err != nil {
		t.Fatal(err)
	}
	accepted, err := repo.RecordCaseDispatch(ctx, r, input)
	if err != nil || len(accepted) != 2 {
		t.Fatal(err)
	}
	if accepted[0].Timestamp.Nanosecond()%1000 != 0 || accepted[0].CreatedAt.IsZero() {
		t.Fatal("receipt not database-normalized")
	}
	first, _ := json.Marshal(accepted)
	retry, err := repo.RecordCaseDispatch(ctx, r, input)
	second, _ := json.Marshal(retry)
	if err != nil || string(first) != string(second) {
		t.Fatal("retry changed evidence", err)
	}
	for _, query := range []string{`UPDATE scan_events SET quantity=99 WHERE case_reference IS NOT NULL`, `UPDATE scan_events SET case_reference=NULL WHERE case_reference IS NOT NULL`, `DELETE FROM scan_events WHERE case_reference IS NOT NULL`, `UPDATE scan_case_receipts SET events='[]'::jsonb`, `DELETE FROM scan_case_receipts`, `DELETE FROM scan_case_events`} {
		if _, err = f.pool.Exec(ctx, query); err == nil {
			t.Fatal("evidence mutable", query)
		}
	}
	wrong := *r
	wrong.ActorID = uuid.New()
	_, err = repo.RecordCaseDispatch(ctx, &wrong, input)
	photoStatus(t, err, 409)
	wrong = *r
	wrong.SHA256 = strings.Repeat("b", 64)
	_, err = repo.RecordCaseDispatch(ctx, &wrong, input)
	photoStatus(t, err, 409)
	wrong = *r
	wrong.TenantID = uuid.New()
	_, err = repo.RecordCaseDispatch(ctx, &wrong, input)
	if err == nil {
		t.Fatal("foreign tenant claimed group")
	}
}

func TestCaseGroupProtocolRequiresEveryLineAndFreezesReferences(t *testing.T) {
	f := photoTest(t)
	r, input := caseGroupFixture(f)
	ctx := context.Background()
	events, err := NewScanEventRepo(f.pool).RecordCaseDispatch(ctx, r, input)
	if err != nil {
		t.Fatal(err)
	}
	repo := NewSessionRepo(f.pool)
	id := uuid.New()
	c := domain.FinalizeSession{ProjectID: r.Dispatch.ProjectID, SessionType: "checkout", EventIDs: []uuid.UUID{events[0].ID}}
	_, _, err = repo.Finalize(ctx, r.TenantID, r.ActorID, id, c)
	photoStatus(t, err, 409)
	if _, err = repo.GetByID(ctx, id, r.TenantID); err == nil {
		t.Fatal("partial group left session")
	}
	c.EventIDs = append(c.EventIDs, events[1].ID)
	proof, created, err := repo.Finalize(ctx, r.TenantID, r.ActorID, id, c)
	if err != nil || !created || proof.Session.ItemsCount != 3 || len(proof.Events) != 2 {
		t.Fatal("group protocol failed", err)
	}
	if proof.Events[0].CaseReference == nil || proof.Events[0].CaseReference.ReceiptSHA256 != r.SHA256 || proof.ManifestJSON == nil || !strings.Contains(*proof.ManifestJSON, `"case_reference"`) || proof.SHA256 == nil || protocolHash([]byte(*proof.ManifestJSON)) != *proof.SHA256 {
		t.Fatal("case provenance lost from protocol")
	}
	before, _ := json.Marshal(proof)
	again, created, err := repo.Finalize(ctx, r.TenantID, r.ActorID, id, c)
	after, _ := json.Marshal(again)
	if err != nil || created || string(before) != string(after) {
		t.Fatal("group protocol retry changed", err)
	}
	_, _, err = repo.Finalize(ctx, r.TenantID, r.ActorID, uuid.New(), c)
	photoStatus(t, err, 409)
}

func TestCaseGroupConcurrentReplayCreatesOneCompleteGroup(t *testing.T) {
	f := photoTest(t)
	r, input := caseGroupFixture(f)
	repo := NewScanEventRepo(f.pool)
	ctx := context.Background()
	type outcome struct {
		events []*domain.ScanEvent
		err    error
	}
	results := make(chan outcome, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			events, err := repo.RecordCaseDispatch(ctx, r, input)
			results <- outcome{events, err}
		}()
	}
	wg.Wait()
	close(results)
	var baseline string
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		raw, _ := json.Marshal(result.events)
		if baseline == "" {
			baseline = string(raw)
		} else if baseline != string(raw) {
			t.Fatal("concurrent receipt differs")
		}
	}
	var groups, events int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM scan_case_receipts),(SELECT count(*) FROM scan_case_events)`).Scan(&groups, &events); err != nil || groups != 1 || events != 2 {
		t.Fatal("duplicate group", groups, events, err)
	}
}

func TestCaseContainerOnlyReturnPersistsNoSyntheticScan(t *testing.T) {
	f := photoTest(t)
	r, _ := caseGroupFixture(f)
	r.Action = "return"
	r.Dispatch.ContainerReturned = true
	r.Dispatch.Status = "returned"
	ctx := context.Background()
	events, err := NewScanEventRepo(f.pool).RecordCaseDispatch(ctx, r, []*domain.ScanEvent{})
	if err != nil || events == nil || len(events) != 0 {
		t.Fatal("invalid empty group", err)
	}
	var groups, rows int
	if err = f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM scan_case_receipts),(SELECT count(*) FROM scan_case_events)`).Scan(&groups, &rows); err != nil || groups != 1 || rows != 0 {
		t.Fatal("invented scan or lost receipt", err)
	}
}
