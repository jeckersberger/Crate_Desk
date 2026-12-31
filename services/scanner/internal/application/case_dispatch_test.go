package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
)

type caseGatewayStub struct {
	receipt    *rental.CaseDispatchReceipt
	resolution *rental.CaseDispatchResolution
	commands   []rental.CaseDispatchCommand
	auth       string
	err        error
}

func (f *caseGatewayStub) ExecuteCaseDispatch(_ context.Context, auth string, _ uuid.UUID, c rental.CaseDispatchCommand) (*rental.CaseDispatchReceipt, error) {
	f.commands = append(f.commands, c)
	f.auth = auth
	return f.receipt, f.err
}
func (f *caseGatewayStub) ResolveCaseDispatch(_ context.Context, auth string, _ uuid.UUID, _ rental.CaseDispatchResolve) (*rental.CaseDispatchResolution, error) {
	f.auth = auth
	return f.resolution, f.err
}

type caseLogStub struct {
	domain.ScanEventRepository
	calls  int
	fail   bool
	events []*domain.ScanEvent
}

func (f *caseLogStub) RecordCaseDispatch(_ context.Context, _ *rental.CaseDispatchReceipt, events []*domain.ScanEvent) ([]*domain.ScanEvent, error) {
	f.calls++
	if f.fail {
		return nil, errors.New("database unavailable")
	}
	f.events = events
	return events, nil
}

func signCase(r *rental.CaseDispatchReceipt) {
	raw, _ := json.Marshal(r)
	fields := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &fields)
	delete(fields, "sha256")
	delete(fields, "manifest_json")
	raw, _ = json.Marshal(fields)
	sum := sha256.Sum256(raw)
	r.ManifestJSON = string(raw)
	r.SHA256 = hex.EncodeToString(sum[:])
}
func caseFixture() (*rental.CaseDispatchReceipt, rental.CaseDispatchCommand) {
	tenant, actor, op, id, caseID, project, equipment, allocation, check := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	at := time.Now().UTC()
	line := rental.CaseDispatchLine{CaseDispatchPlanLine: rental.CaseDispatchPlanLine{EquipmentID: equipment, AllocationID: allocation, Quantity: 2}, CheckedOut: 2, Outstanding: 2}
	d := &rental.CaseDispatch{ID: id, TenantID: tenant, CaseID: caseID, ProjectID: project, Revision: 4, Status: "checked_out", Lines: []rental.CaseDispatchLine{line}, Policy: rental.CasePolicy{CaseID: caseID, TenantID: tenant, Revision: 2}, Check: &rental.CaseDispatchCheckReport{ID: check, DispatchID: id, DispatchRevision: 3, Eligible: true, SHA256: "checked-proof"}}
	d.Snapshot.Case.ID = caseID
	m := rental.CaseDispatchMovement{EquipmentID: equipment, Quantity: 2, Result: rental.Result{OperationID: uuid.NewSHA1(op, []byte("case-movement:"+equipment.String())), Action: "checkout", StockRevision: 8, AcceptedAt: at, Allocation: rental.Allocation{ID: allocation, ProjectID: project, EquipmentID: equipment}}, Before: rental.StockSnapshot{EquipmentID: equipment, StockRevision: 7}, After: rental.StockSnapshot{EquipmentID: equipment, StockRevision: 8}}
	r := &rental.CaseDispatchReceipt{OperationID: op, TenantID: tenant, ActorID: actor, Action: "checkout", AcceptedAt: at, Dispatch: d, Movements: []rental.CaseDispatchMovement{m}}
	signCase(r)
	c := rental.CaseDispatchCommand{OperationID: op, Action: "checkout", ExpectedRevision: 3, CheckID: &check, CheckSHA256: "checked-proof"}
	return r, c
}
func caseTestService(g *caseGatewayStub, log *caseLogStub) *ScanService {
	s := NewScanService(log, nil, "", zerolog.Nop())
	s.caseGateway = g
	return s
}
func caseStatus(t *testing.T, err error, status int) {
	t.Helper()
	var app *apperrors.AppError
	if !errors.As(err, &app) || app.HTTPStatus != status {
		t.Fatalf("want status%d got%v", status, err)
	}
}

func TestCaseAcceptedLogFailureExactRetryAndProvenance(t *testing.T) {
	r, c := caseFixture()
	g := &caseGatewayStub{receipt: r}
	log := &caseLogStub{fail: true}
	s := caseTestService(g, log)
	ctx := context.Background()
	_, err := s.CaseDispatch(ctx, r.TenantID, r.ActorID, r.Dispatch.ID, c, "Bearer owner")
	caseStatus(t, err, 503)
	log.fail = false
	result, err := s.CaseDispatch(ctx, r.TenantID, r.ActorID, r.Dispatch.ID, c, "Bearer owner")
	if err != nil || len(result.Events) != 1 || len(g.commands) != 2 || !reflect.DeepEqual(g.commands[0], g.commands[1]) || g.auth != "Bearer owner" {
		t.Fatal("retry lost exact group", err)
	}
	e := result.Events[0]
	ref := e.CaseReference
	if e.ID != r.Movements[0].Result.OperationID || e.Quantity != 2 || e.StockRevision != 8 || ref == nil || ref.DispatchID != r.Dispatch.ID || ref.CaseID != r.Dispatch.CaseID || ref.OperationID != c.OperationID || ref.ReceiptSHA256 != r.SHA256 || ref.CheckID == nil || *ref.CheckID != *c.CheckID || ref.CheckSHA256 != c.CheckSHA256 || ref.PolicyRevision != 2 || !e.Timestamp.Equal(r.AcceptedAt) || !e.SourceUnassigned {
		t.Fatal("event lost authoritative evidence")
	}
}

func TestCaseRejectsForeignForgedMismatchedOrIncompleteReceipts(t *testing.T) {
	mutations := map[string]func(*rental.CaseDispatchReceipt){
		"tenant":         func(r *rental.CaseDispatchReceipt) { r.TenantID = uuid.New() },
		"actor":          func(r *rental.CaseDispatchReceipt) { r.ActorID = uuid.New() },
		"operation":      func(r *rental.CaseDispatchReceipt) { r.OperationID = uuid.New() },
		"dispatch":       func(r *rental.CaseDispatchReceipt) { r.Dispatch.ID = uuid.New() },
		"revision":       func(r *rental.CaseDispatchReceipt) { r.Dispatch.Revision++ },
		"quantity":       func(r *rental.CaseDispatchReceipt) { r.Movements[0].Quantity++ },
		"allocation":     func(r *rental.CaseDispatchReceipt) { r.Movements[0].Result.Allocation.ID = uuid.New() },
		"project":        func(r *rental.CaseDispatchReceipt) { r.Movements[0].Result.Allocation.ProjectID = uuid.New() },
		"child-id":       func(r *rental.CaseDispatchReceipt) { r.Movements[0].Result.OperationID = uuid.New() },
		"timestamp":      func(r *rental.CaseDispatchReceipt) { r.Movements[0].Result.AcceptedAt = r.AcceptedAt.Add(time.Second) },
		"empty":          func(r *rental.CaseDispatchReceipt) { r.Movements = nil },
		"duplicates":     func(r *rental.CaseDispatchReceipt) { r.Movements = append(r.Movements, r.Movements[0]) },
		"unapproved":     func(r *rental.CaseDispatchReceipt) { r.Dispatch.Check.Eligible = false },
		"wrong-location": func(r *rental.CaseDispatchReceipt) { id := uuid.New(); r.Movements[0].Result.FromLocationID = &id },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			r, c := caseFixture()
			tenant, actor, target := r.TenantID, r.ActorID, r.Dispatch.ID
			mutate(r)
			signCase(r)
			log := &caseLogStub{}
			s := caseTestService(&caseGatewayStub{receipt: r}, log)
			_, err := s.CaseDispatch(context.Background(), tenant, actor, target, c, "Bearer owner")
			caseStatus(t, err, 502)
			if log.calls != 0 {
				t.Fatal("invalid receipt logged")
			}
		})
	}
	r, c := caseFixture()
	r.Movements[0].Quantity = 99
	log := &caseLogStub{}
	_, err := caseTestService(&caseGatewayStub{receipt: r}, log).CaseDispatch(context.Background(), r.TenantID, r.ActorID, r.Dispatch.ID, c, "Bearer owner")
	caseStatus(t, err, 502)
}

func TestCaseResolutionRepairsLogAndCancelledCreatesNoEvents(t *testing.T) {
	r, c := caseFixture()
	raw, _ := json.Marshal(c)
	id := r.Dispatch.ID
	resolve := rental.CaseDispatchResolve{TargetID: &id, Action: c.Action, Command: raw}
	proof := &rental.CaseDispatchResolution{OperationID: c.OperationID, TenantID: r.TenantID, ActorID: r.ActorID, TargetID: &id, Action: c.Action, Outcome: "accepted", ResolvedAt: r.AcceptedAt, Command: raw, Receipt: r}
	log := &caseLogStub{}
	g := &caseGatewayStub{resolution: proof}
	s := caseTestService(g, log)
	result, err := s.ResolveCaseDispatch(context.Background(), r.TenantID, r.ActorID, c.OperationID, resolve, "Bearer owner")
	if err != nil || len(result.Events) != 1 || log.calls != 1 || len(g.commands) != 0 {
		t.Fatal("resolution resubmitted physical command or lost log", err)
	}
	proof.Outcome = "cancelled"
	proof.Receipt = nil
	result, err = s.ResolveCaseDispatch(context.Background(), r.TenantID, r.ActorID, c.OperationID, resolve, "Bearer owner")
	if err != nil || result.Events == nil || len(result.Events) != 0 || log.calls != 1 {
		t.Fatal("cancelled resolution invented event", err)
	}
	wrong := c
	wrong.ExpectedRevision++
	proof.Command, _ = json.Marshal(wrong)
	_, err = s.ResolveCaseDispatch(context.Background(), r.TenantID, r.ActorID, c.OperationID, resolve, "Bearer owner")
	caseStatus(t, err, 502)
}

func TestCasePartialDamagedReturnAndContainerOnlyReceipt(t *testing.T) {
	r, _ := caseFixture()
	r.Action = "return"
	r.Dispatch.Revision = 6
	r.Movements[0].Quantity = 1
	r.Movements[0].Disposition = "damaged"
	r.Movements[0].Result.Action = "checkin"
	id := uuid.New()
	r.Movements[0].Result.ToLocationID = &id
	c := rental.CaseDispatchCommand{OperationID: r.OperationID, Action: "return", ExpectedRevision: 5, Returns: []rental.CaseDispatchReturn{{EquipmentID: r.Movements[0].EquipmentID, Quantity: 1, Disposition: "damaged", ToLocationID: &id}}}
	signCase(r)
	log := &caseLogStub{}
	s := caseTestService(&caseGatewayStub{receipt: r}, log)
	result, err := s.CaseDispatch(context.Background(), r.TenantID, r.ActorID, r.Dispatch.ID, c, "Bearer owner")
	if err != nil || result.Events[0].Action != "checkin" || result.Events[0].Disposition != "damaged" || result.Events[0].SourceUnassigned || *result.Events[0].ToLocationID != id {
		t.Fatal("damaged return evidence incorrect", err)
	}
	r.Movements = []rental.CaseDispatchMovement{}
	r.Dispatch.Status = "returned"
	r.Dispatch.ContainerReturned = true
	c.Returns = []rental.CaseDispatchReturn{}
	yes := true
	c.ContainerReturned = &yes
	signCase(r)
	result, err = s.CaseDispatch(context.Background(), r.TenantID, r.ActorID, r.Dispatch.ID, c, "Bearer owner")
	if err != nil || result.Events == nil || len(result.Events) != 0 || log.calls != 2 {
		t.Fatal("container-only return invented movement", err)
	}
}
