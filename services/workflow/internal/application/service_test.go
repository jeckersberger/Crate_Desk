package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

// fakeStore keeps one definition and one instance in memory.
type fakeStore struct {
	def     *domain.WorkflowDefinition
	inst    *domain.WorkflowInstance
	history []domain.WorkflowAction
}

type fakeDefs struct{ *fakeStore }

func (f fakeDefs) Create(_ context.Context, d *domain.WorkflowDefinition) error {
	f.def = d
	return nil
}
func (f fakeDefs) GetByID(_ context.Context, id, tenant uuid.UUID) (*domain.WorkflowDefinition, error) {
	if f.def == nil || f.def.ID != id || f.def.TenantID != tenant {
		return nil, domain.ErrDefinitionNotFound
	}
	copied := *f.def
	return &copied, nil
}
func (f fakeDefs) List(context.Context, uuid.UUID, domain.DefinitionFilter) ([]*domain.WorkflowDefinition, int64, error) {
	return nil, 0, nil
}
func (f fakeDefs) Update(_ context.Context, d *domain.WorkflowDefinition) error {
	f.def = d
	return nil
}

type fakeInstances struct{ *fakeStore }

func (f fakeInstances) Create(_ context.Context, i *domain.WorkflowInstance, a *domain.WorkflowAction) error {
	copied := *i
	f.inst, f.history = &copied, []domain.WorkflowAction{*a}
	return nil
}
func (f fakeInstances) GetByID(_ context.Context, id, tenant uuid.UUID) (*domain.WorkflowInstance, error) {
	if f.inst == nil || f.inst.ID != id || f.inst.TenantID != tenant {
		return nil, domain.ErrInstanceNotFound
	}
	copied := *f.inst
	copied.Actions = f.history
	return &copied, nil
}
func (f fakeInstances) List(context.Context, uuid.UUID, domain.InstanceFilter) ([]*domain.WorkflowInstance, int64, error) {
	return nil, 0, nil
}
func (f fakeInstances) Update(_ context.Context, i *domain.WorkflowInstance, a *domain.WorkflowAction) error {
	copied := *i
	copied.Revision++
	f.inst, f.history = &copied, append(f.history, *a)
	return nil
}
func (f fakeInstances) AddAction(_ context.Context, _, _ uuid.UUID, a *domain.WorkflowAction) error {
	f.history = append(f.history, *a)
	return nil
}

type fakeServices struct {
	lookupErr, notifyErr error
	sent                 []domain.Notification
}

func (f *fakeServices) ProjectName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Stadtfest", f.lookupErr
}
func (f *fakeServices) UserName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Alex Beispiel", f.lookupErr
}
func (f *fakeServices) Notify(_ context.Context, _ string, n domain.Notification) error {
	f.sent = append(f.sent, n)
	return f.notifyErr
}

func setup() (*DefinitionService, *InstanceService, *fakeStore, *fakeServices, Caller) {
	store, services := &fakeStore{}, &fakeServices{}
	caller := Caller{TenantID: uuid.New(), Actor: domain.Actor{ID: uuid.New(), Name: "leitung@example.invalid", Role: "manager"}, Authorization: "Bearer x"}
	return NewDefinitionService(fakeDefs{store}, services, zerolog.Nop()),
		NewInstanceService(fakeInstances{store}, fakeDefs{store}, services, services, zerolog.Nop()),
		store, services, caller
}

func historyOf(inst *domain.WorkflowInstance) string {
	out := ""
	for _, a := range inst.Actions {
		out += a.Action + " "
	}
	return out
}

func TestStepRecipientIsNotifiedWhenTheStepBecomesDue(t *testing.T) {
	defs, instances, _, services, caller := setup()
	ctx, recipient := context.Background(), uuid.New()
	def, err := defs.Create(ctx, caller, CreateDefinitionRequest{Name: "Rücknahme", Steps: []StepInput{{Name: "Zählen"}, {Name: "Prüfen", NotifyUserID: &recipient}, {Name: "Abrechnen"}}})
	if err != nil || def.Steps[1].NotifyUserName != "Alex Beispiel" {
		t.Fatalf("%+v, %v", def, err)
	}
	project := uuid.New()
	inst, err := instances.Create(ctx, caller, CreateInstanceRequest{DefinitionID: def.ID, ReferenceType: "project", ReferenceID: &project})
	if err != nil || inst.ReferenceLabel != "Stadtfest" || len(services.sent) != 0 || historyOf(inst) != "started " {
		t.Fatalf("%+v, %d sent, %v", inst, len(services.sent), err)
	}

	inst, err = instances.PerformAction(ctx, caller, inst.ID, PerformActionRequest{Action: "complete", ExpectedRevision: 1})
	if err != nil || historyOf(inst) != "started complete notified " || len(services.sent) != 1 {
		t.Fatalf("%s, %+v, %v", historyOf(inst), services.sent, err)
	}
	if n := services.sent[0]; n.UserID != recipient || n.Title != "Rücknahme" || n.Message != "Schritt 2 von 3: Prüfen (Stadtfest)" || n.InstanceID != inst.ID {
		t.Fatalf("notification %+v", n)
	}

	services.notifyErr = errors.New("down")
	inst, err = instances.NotifyAgain(ctx, caller, inst.ID)
	if err != nil || historyOf(inst) != "started complete notified notify_failed " {
		t.Fatalf("failure must be visible in the history: %s, %v", historyOf(inst), err)
	}
	inst, err = instances.PerformAction(ctx, caller, inst.ID, PerformActionRequest{Action: "complete", ExpectedRevision: 2})
	if err != nil || inst.CurrentStep != 2 || inst.Status != domain.StatusActive {
		t.Fatalf("%+v, %v", inst, err)
	}
	if _, err = instances.NotifyAgain(ctx, caller, inst.ID); !errors.Is(err, domain.ErrNoRecipient) {
		t.Fatalf("notify without recipient: %v", err)
	}
}

func TestRunningInstanceKeepsItsSteps(t *testing.T) {
	defs, instances, _, _, caller := setup()
	ctx := context.Background()
	def, err := defs.CreateFromTemplate(ctx, caller, GetDefaultTemplates()[0].Name, "de")
	if err != nil {
		t.Fatal(err)
	}
	inst, err := instances.Create(ctx, caller, CreateInstanceRequest{DefinitionID: def.ID, ReferenceLabel: " Lager Nord "})
	if err != nil || inst.ReferenceLabel != "Lager Nord" || inst.ReferenceType != "" {
		t.Fatalf("%+v, %v", inst, err)
	}
	if _, err = defs.Update(ctx, caller, def.ID, UpdateDefinitionRequest{Steps: &[]StepInput{{Name: "Neu"}}}); err != nil {
		t.Fatal(err)
	}
	inst, err = instances.GetByID(ctx, inst.ID, caller.TenantID)
	if err != nil || len(inst.Steps) != len(GetDefaultTemplates()[0].Steps) {
		t.Fatalf("steps changed: %+v, %v", inst.Steps, err)
	}
}

func TestStartIsRejected(t *testing.T) {
	defs, instances, store, services, caller := setup()
	ctx, project := context.Background(), uuid.New()
	def, err := defs.Create(ctx, caller, CreateDefinitionRequest{Name: "A", Steps: []StepInput{{Name: "B"}}})
	if err != nil {
		t.Fatal(err)
	}
	foreign := caller
	foreign.TenantID = uuid.New()
	start := func(c Caller, req CreateInstanceRequest) error {
		req.DefinitionID = def.ID
		_, err := instances.Create(ctx, c, req)
		return err
	}
	if err := start(foreign, CreateInstanceRequest{}); !errors.Is(err, domain.ErrDefinitionNotFound) {
		t.Errorf("foreign definition: %v", err)
	}
	for _, req := range []CreateInstanceRequest{{ReferenceType: "project"}, {ReferenceID: &project}, {ReferenceType: "invoice", ReferenceID: &project}, {ReferenceType: "project", ReferenceID: &project, ReferenceLabel: "x"}} {
		if err := start(caller, req); !errors.Is(err, domain.ErrInvalidReference) {
			t.Errorf("%+v: %v", req, err)
		}
	}
	services.lookupErr = domain.ErrProjectNotFound
	if err := start(caller, CreateInstanceRequest{ReferenceType: "project", ReferenceID: &project}); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Errorf("unknown project: %v", err)
	}
	inactive := false
	if _, err := defs.Update(ctx, caller, def.ID, UpdateDefinitionRequest{IsActive: &inactive}); err != nil {
		t.Fatal(err)
	}
	if err := start(caller, CreateInstanceRequest{}); !errors.Is(err, domain.ErrDefinitionInactive) {
		t.Errorf("inactive definition: %v", err)
	}
	if store.inst != nil {
		t.Error("a rejected start was stored")
	}
}

func TestStaleRevisionIsRejected(t *testing.T) {
	defs, instances, _, _, caller := setup()
	ctx := context.Background()
	def, err := defs.Create(ctx, caller, CreateDefinitionRequest{Name: "A", Steps: []StepInput{{Name: "B"}, {Name: "C"}}})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := instances.Create(ctx, caller, CreateInstanceRequest{DefinitionID: def.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, revision := range []int{0, 2} {
		if _, err := instances.PerformAction(ctx, caller, inst.ID, PerformActionRequest{Action: "complete", ExpectedRevision: revision}); !errors.Is(err, domain.ErrRevisionConflict) {
			t.Errorf("revision %d: %v", revision, err)
		}
	}
}

func TestUnknownRecipientIsNotStored(t *testing.T) {
	defs, _, store, services, caller := setup()
	services.lookupErr = domain.ErrRecipientNotFound
	user := uuid.New()
	if _, err := defs.Create(context.Background(), caller, CreateDefinitionRequest{Name: "A", Steps: []StepInput{{Name: "B", NotifyUserID: &user}}}); !errors.Is(err, domain.ErrRecipientNotFound) || store.def != nil {
		t.Fatalf("stored %+v, %v", store.def, err)
	}
}

func TestTemplatesAreValidDefinitions(t *testing.T) {
	defs, _, _, _, caller := setup()
	for _, template := range defs.ListTemplates() {
		if _, err := defs.CreateFromTemplate(context.Background(), caller, template.Name, "de"); err != nil {
			t.Errorf("%s: %v", template.Name, err)
		}
	}
	if _, err := defs.CreateFromTemplate(context.Background(), caller, "Gibt es nicht", "de"); !errors.Is(err, domain.ErrTemplateNotFound) {
		t.Errorf("unknown template: %v", err)
	}
}

func TestAssignedUserMayOnlyCompleteTheirDueStep(t *testing.T) {
	defs, instances, store, services, manager := setup()
	ctx := context.Background()
	as := func(id uuid.UUID, role string) Caller {
		return Caller{TenantID: manager.TenantID, Actor: domain.Actor{ID: id, Name: role + "@example.invalid", Role: role}, Authorization: "Bearer x"}
	}
	first, second := uuid.New(), uuid.New()
	def, err := defs.Create(ctx, manager, CreateDefinitionRequest{Name: "A", Steps: []StepInput{{Name: "B", NotifyUserID: &first}, {Name: "C", NotifyUserID: &second}, {Name: "D"}}})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := instances.Create(ctx, manager, CreateInstanceRequest{DefinitionID: def.ID})
	if err != nil {
		t.Fatal(err)
	}
	perform := func(caller Caller, action string) error {
		_, err := instances.PerformAction(ctx, caller, inst.ID, PerformActionRequest{Action: action, ExpectedRevision: store.inst.Revision})
		return err
	}
	forbidden := func(what string, caller Caller, action string) {
		t.Helper()
		before := *store.inst
		if err := perform(caller, action); !errors.Is(err, domain.ErrNotAssigned) {
			t.Errorf("%s: %v", what, err)
		}
		if store.inst.Revision != before.Revision || store.inst.CurrentStep != before.CurrentStep || store.inst.Status != before.Status {
			t.Errorf("%s changed the workflow", what)
		}
	}

	forbidden("step assigned to someone else", as(second, "user"), domain.ActionComplete)
	forbidden("assigned viewer", as(first, "viewer"), domain.ActionComplete)
	forbidden("unknown role", as(first, ""), domain.ActionComplete)
	forbidden("cancel by assignee", as(first, "user"), domain.ActionCancel)
	foreign := as(first, "user")
	foreign.TenantID = uuid.New()
	if err := perform(foreign, domain.ActionComplete); !errors.Is(err, domain.ErrInstanceNotFound) {
		t.Errorf("foreign tenant: %v", err)
	}

	if err := perform(as(first, "user"), domain.ActionComplete); err != nil {
		t.Fatalf("assigned user: %v", err)
	}
	last := store.history[len(store.history)-2] // followed by the notification for the next step
	if store.inst.CurrentStep != 1 || last.Action != domain.ActionComplete || *last.PerformedBy != first || len(services.sent) != 2 || services.sent[1].UserID != second {
		t.Fatalf("instance %+v, history %+v, sent %+v", store.inst, last, services.sent)
	}
	forbidden("own step that is already done", as(first, "user"), domain.ActionComplete)
	forbidden("reopen by former assignee", as(first, "user"), domain.ActionReopen)
	if _, err := instances.PerformAction(ctx, as(first, "user"), inst.ID, PerformActionRequest{Action: domain.ActionComplete, ExpectedRevision: 1}); !errors.Is(err, domain.ErrRevisionConflict) {
		t.Errorf("repeated request: %v", err)
	}
	if err := perform(manager, domain.ActionComplete); err != nil {
		t.Fatalf("manager completes a step assigned to someone else: %v", err)
	}
	forbidden("step without assignee", as(second, "user"), domain.ActionComplete)
}
