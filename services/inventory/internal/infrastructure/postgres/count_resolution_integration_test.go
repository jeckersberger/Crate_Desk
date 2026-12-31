package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"reflect"
	"sync"
	"testing"
)

func resolutionRequest(id *uuid.UUID, c any) rental.CountResolve {
	raw, _ := json.Marshal(c)
	return rental.CountResolve{CountID: id, Command: raw}
}
func sameResolution(t *testing.T, a, b any) {
	t.Helper()
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	var v, w any
	_ = json.Unmarshal(x, &v)
	_ = json.Unmarshal(y, &w)
	if !reflect.DeepEqual(v, w) {
		t.Fatalf("resolution changed: %s != %s", x, y)
	}
}
func TestCountResolutionFenceCreateAndStableReplay(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	c := rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil}}
	req := resolutionRequest(nil, c)
	result, err := f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "cancelled" || result.Receipt != nil || result.CountID != uuid.NewSHA1(f.tenant, []byte("stock-count:"+c.OperationID.String())) {
		t.Fatal("invalid fence", result)
	}
	for i := 0; i < 3; i++ {
		retry, err := f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, req)
		if err != nil {
			t.Fatal(err)
		}
		sameResolution(t, result, retry)
	}
	_, err = f.repo.CreateCount(ctx, f.tenant, f.actor, c, allowLocation)
	requireConflict(t, err)
	_, err = f.repo.ResolveCount(ctx, f.tenant, uuid.New(), c.OperationID, req)
	requireConflict(t, err)
	c.Notes = "changed"
	_, err = f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, resolutionRequest(nil, c))
	requireConflict(t, err)
	var n int
	if err = f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM stock_counts)+(SELECT count(*) FROM rental_operations)+(SELECT count(*) FROM rental_outbox)`).Scan(&n); err != nil || n != 0 {
		t.Fatal("fence changed authority", n, err)
	}
	if _, err = f.pool.Exec(ctx, `DELETE FROM stock_count_resolutions WHERE tenant_id=$1`, f.tenant); err == nil {
		t.Fatal("fence deletion permitted")
	}
	other, err := f.repo.ResolveCount(ctx, uuid.New(), uuid.New(), c.OperationID, resolutionRequest(nil, c))
	if err != nil || other.Outcome != "cancelled" {
		t.Fatal("tenant isolation", err)
	}
}
func TestCountResolutionAcceptedAndMissingCount(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	c := rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil}}
	accepted, err := f.repo.CreateCount(ctx, f.tenant, f.actor, c, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, resolutionRequest(nil, c))
	if err != nil || got.Outcome != "accepted" {
		t.Fatal(got, err)
	}
	sameResolution(t, accepted, got.Receipt)
	retry, err := f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, resolutionRequest(nil, c))
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, got, retry)
	id := uuid.New()
	m := rental.CountCommand{OperationID: uuid.New(), Action: "measure", ExpectedRevision: countNumber(1), EquipmentID: &f.equipment, MeasuredAvailable: countNumber(2), MeasuredBlocked: countNumber(0)}
	got, err = f.repo.ResolveCount(ctx, f.tenant, f.actor, m.OperationID, resolutionRequest(&id, m))
	if err != nil || got.Outcome != "cancelled" {
		t.Fatal(got, err)
	}
	_, err = f.repo.ExecuteCount(ctx, f.tenant, f.actor, id, m, allowLocation)
	requireConflict(t, err)
	if f.stock(t).QuantityAvailable != 5 {
		t.Fatal("resolution changed stock")
	}
}
func TestCountResolveExecuteRaceExactlyOneOutcome(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	for i := 0; i < 12; i++ {
		created := f.createCount(t, nil, nil)
		id := created.CountID
		c := rental.CountCommand{OperationID: uuid.New(), Action: "measure", ExpectedRevision: countNumber(1), EquipmentID: &f.equipment, MeasuredAvailable: countNumber(4), MeasuredBlocked: countNumber(1)}
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		var receipt *rental.CountResult
		var resolution *rental.CountResolution
		var executeErr, resolveErr error
		go func() {
			defer wg.Done()
			<-start
			receipt, executeErr = f.repo.ExecuteCount(ctx, f.tenant, f.actor, id, c, allowLocation)
		}()
		go func() {
			defer wg.Done()
			<-start
			resolution, resolveErr = f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, resolutionRequest(&id, c))
		}()
		close(start)
		wg.Wait()
		if resolveErr != nil {
			t.Fatal(resolveErr)
		}
		detail := f.countDetail(t, id)
		if resolution.Outcome == "accepted" {
			if executeErr != nil || receipt == nil || detail.Check.Revision != 2 {
				t.Fatal("accepted operation lost", executeErr)
			}
			sameResolution(t, receipt, resolution.Receipt)
		} else {
			requireConflict(t, executeErr)
			if detail.Check.Revision != 1 || detail.Check.MeasuredLineCount != 0 {
				t.Fatal("cancelled operation modified count")
			}
			_, err := f.repo.ExecuteCount(ctx, f.tenant, f.actor, id, c, allowLocation)
			requireConflict(t, err)
		}
	}
	if f.stock(t).QuantityAvailable != 5 {
		t.Fatal("measure resolution changed physical stock")
	}
}
func TestCountRFIDBaselineIsFrozenAndLegacyUnknown(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	_, err := f.pool.Exec(ctx, `UPDATE equipment SET rfid_tag='E2001234' WHERE id=$1`, f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	created := f.createCount(t, nil, nil)
	first := f.countDetail(t, created.CountID).Equipment[0]
	if first.RFID == nil || first.RFID.RFIDTag == nil || *first.RFID.RFIDTag != "E2001234" || first.RFID.RFIDRevision != 1 {
		t.Fatal("missing frozen identifier")
	}
	_, err = f.pool.Exec(ctx, `UPDATE equipment SET rfid_tag=NULL WHERE id=$1`, f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	if *f.countDetail(t, created.CountID).Equipment[0].RFID.RFIDTag != "E2001234" {
		t.Fatal("baseline silently changed")
	}
	c := f.countCommand(t, created.CountID, "recount_equipment")
	c.EquipmentID = &f.equipment
	f.mustCount(t, created.CountID, c)
	next := f.countDetail(t, created.CountID).Equipment[0]
	if next.RFID == nil || next.RFID.RFIDRevision != 2 || next.RFID.RFIDTag != nil {
		t.Fatal("recount did not refresh identifier")
	}
	_, err = f.pool.Exec(ctx, `UPDATE stock_count_equipment SET baseline=baseline-'rfid' WHERE tenant_id=$1 AND count_id=$2`, f.tenant, created.CountID)
	if err != nil {
		t.Fatal(err)
	}
	if f.countDetail(t, created.CountID).Equipment[0].RFID != nil {
		t.Fatal("fabricated legacy RFID snapshot")
	}
}
func TestCountStaleUncertainMeasurementCanBeFencedAndReplaced(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	created := f.createCount(t, nil, nil)
	id := created.CountID
	old := rental.CountCommand{OperationID: uuid.New(), Action: "measure", ExpectedRevision: countNumber(1), EquipmentID: &f.equipment, MeasuredAvailable: countNumber(4), MeasuredBlocked: countNumber(0)}
	other := old
	other.OperationID = uuid.New()
	accepted := f.mustCount(t, id, other)
	_, err := f.repo.ExecuteCount(ctx, f.tenant, f.actor, id, old, allowLocation)
	requireConflict(t, err)
	fenced, err := f.repo.ResolveCount(ctx, f.tenant, f.actor, old.OperationID, resolutionRequest(&id, old))
	if err != nil || fenced.Outcome != "cancelled" {
		t.Fatal(fenced, err)
	}
	resolved, err := f.repo.ResolveCount(ctx, f.tenant, f.actor, other.OperationID, resolutionRequest(&id, other))
	if err != nil || resolved.Outcome != "accepted" {
		t.Fatal(resolved, err)
	}
	sameResolution(t, accepted, resolved.Receipt)
	replacement := old
	replacement.OperationID = uuid.New()
	replacement.ExpectedRevision = countNumber(2)
	f.mustCount(t, id, replacement)
	_, err = f.repo.ExecuteCount(ctx, f.tenant, f.actor, id, old, allowLocation)
	requireConflict(t, err)
	if f.countDetail(t, id).Check.Revision != 3 || f.stock(t).QuantityAvailable != 5 {
		t.Fatal("fence lost count state or changed stock")
	}
	var audits int
	if err = f.pool.QueryRow(ctx, `SELECT count(*) FROM stock_count_audit WHERE tenant_id=$1 AND count_id=$2`, f.tenant, id).Scan(&audits); err != nil || audits != 3 {
		t.Fatal("unexpected audit mutation", audits, err)
	}
}
func TestCountResolveCreateRace(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		c := rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil}}
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		var accepted *rental.CountResult
		var resolution *rental.CountResolution
		var executeErr, resolveErr error
		go func() {
			defer wg.Done()
			<-start
			accepted, executeErr = f.repo.CreateCount(ctx, f.tenant, f.actor, c, allowLocation)
		}()
		go func() {
			defer wg.Done()
			<-start
			resolution, resolveErr = f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, resolutionRequest(nil, c))
		}()
		close(start)
		wg.Wait()
		if resolveErr != nil {
			t.Fatal(resolveErr)
		}
		if resolution.Outcome == "accepted" {
			if executeErr != nil {
				t.Fatal(executeErr)
			}
			sameResolution(t, accepted, resolution.Receipt)
		} else {
			requireConflict(t, executeErr)
			_, err := f.repo.CreateCount(ctx, f.tenant, f.actor, c, allowLocation)
			requireConflict(t, err)
		}
	}
}
