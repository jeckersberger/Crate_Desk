package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var tester = Actor{ID: uuid.New(), Name: "leitung@example.invalid"}

func running(steps int) *WorkflowInstance {
	inst := &WorkflowInstance{Status: StatusActive}
	for range steps {
		inst.Steps = append(inst.Steps, WorkflowStep{Name: "Schritt"})
	}
	return inst
}

func TestEveryStepMustBeCompleted(t *testing.T) {
	inst := running(3)
	for i := range 3 {
		if inst.Status != StatusActive || inst.CompletedAt != nil || inst.DueStep() == nil {
			t.Fatalf("finished before step %d: %+v", i, inst)
		}
		action, err := inst.Apply(ActionComplete, " erledigt ", tester, time.Now())
		if err != nil || action.Step != i || action.Comment != "erledigt" || *action.PerformedBy != tester.ID || action.PerformedByName != tester.Name {
			t.Fatalf("step %d: %+v, %v", i, action, err)
		}
	}
	if inst.Status != StatusCompleted || inst.CompletedAt == nil || inst.CurrentStep != 3 || inst.DueStep() != nil {
		t.Fatalf("not completed: %+v", inst)
	}
	if _, err := inst.Apply(ActionComplete, "", tester, time.Now()); !errors.Is(err, ErrInstanceClosed) {
		t.Fatalf("completed twice: %v", err)
	}
}

func TestReopenRestoresTheLastStep(t *testing.T) {
	inst := running(1)
	if _, err := inst.Apply(ActionReopen, "", tester, time.Now()); !errors.Is(err, ErrNothingToReopen) {
		t.Fatalf("reopened nothing: %v", err)
	}
	if _, err := inst.Apply(ActionComplete, "", tester, time.Now()); err != nil {
		t.Fatal(err)
	}
	action, err := inst.Apply(ActionReopen, "", tester, time.Now())
	if err != nil || action.Step != 0 || inst.Status != StatusActive || inst.CurrentStep != 0 || inst.CompletedAt != nil {
		t.Fatalf("%+v %+v %v", inst, action, err)
	}
}

func TestCancelledIsFinal(t *testing.T) {
	inst := running(2)
	if _, err := inst.Apply(ActionCancel, "Kunde sagt ab", tester, time.Now()); err != nil || inst.Status != StatusCancelled || inst.CompletedAt == nil {
		t.Fatalf("%+v, %v", inst, err)
	}
	for _, action := range []string{ActionComplete, ActionReopen, ActionCancel} {
		if _, err := inst.Apply(action, "", tester, time.Now()); !errors.Is(err, ErrInstanceClosed) {
			t.Errorf("%s after cancel: %v", action, err)
		}
	}
}

func TestApplyRejectsInvalidInput(t *testing.T) {
	for _, action := range []string{"", "approve", "escalate", ActionStarted, ActionNotified} {
		if _, err := running(1).Apply(action, "", tester, time.Now()); !errors.Is(err, ErrInvalidAction) {
			t.Errorf("Apply(%q) = %v", action, err)
		}
	}
	if _, err := running(1).Apply(ActionCancel, strings.Repeat("ä", 2001), tester, time.Now()); !errors.Is(err, ErrTextTooLong) {
		t.Errorf("long comment: %v", err)
	}
}

func TestDefinitionValidate(t *testing.T) {
	steps := []WorkflowStep{{Name: " Zählen "}}
	for name, tt := range map[string]struct {
		def  WorkflowDefinition
		want error
	}{
		"valid":          {WorkflowDefinition{Name: " Rücknahme ", Steps: steps}, nil},
		"no name":        {WorkflowDefinition{Name: "  ", Steps: steps}, ErrMissingName},
		"no steps":       {WorkflowDefinition{Name: "A"}, ErrInvalidSteps},
		"unnamed step":   {WorkflowDefinition{Name: "A", Steps: []WorkflowStep{{Name: " "}}}, ErrInvalidSteps},
		"too many steps": {WorkflowDefinition{Name: "A", Steps: make([]WorkflowStep, MaxSteps+1)}, ErrInvalidSteps},
		"long text":      {WorkflowDefinition{Name: "A", Description: strings.Repeat("x", 2001), Steps: steps}, ErrTextTooLong},
	} {
		if err := tt.def.Validate(); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
		if tt.want == nil && (tt.def.Name != "Rücknahme" || tt.def.Steps[0].Name != "Zählen") {
			t.Errorf("%s: not trimmed: %+v", name, tt.def)
		}
	}
}
