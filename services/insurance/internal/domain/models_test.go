package domain

import (
	"testing"
	"time"
)

func TestValidateClaimTransition(t *testing.T) {
	// Happy path — full workflow
	workflow := []struct{ from, to string }{
		{"reported", "assessed"},
		{"assessed", "documented"},
		{"documented", "repair_approved"},
		{"repair_approved", "claim_submitted"},
		{"claim_submitted", "claim_approved"},
		{"claim_approved", "closed"},
	}
	for _, step := range workflow {
		t.Run(step.from+"->"+step.to, func(t *testing.T) {
			if !ValidateClaimTransition(step.from, step.to) {
				t.Errorf("transition %s -> %s should be valid", step.from, step.to)
			}
		})
	}

	// Invalid transitions
	invalid := []struct{ from, to string }{
		{"reported", "closed"},
		{"reported", "documented"},
		{"assessed", "closed"},
		{"closed", "reported"},
		{"unknown", "reported"},
	}
	for _, step := range invalid {
		t.Run("invalid_"+step.from+"->"+step.to, func(t *testing.T) {
			if ValidateClaimTransition(step.from, step.to) {
				t.Errorf("transition %s -> %s should be invalid", step.from, step.to)
			}
		})
	}
}

func TestValidClaimStatuses(t *testing.T) {
	expected := []string{
		"reported", "assessed", "documented", "repair_approved",
		"claim_submitted", "claim_approved", "closed", "rejected",
	}
	for _, s := range expected {
		if !ValidClaimStatuses[s] {
			t.Errorf("ValidClaimStatuses[%q] = false, want true", s)
		}
	}

	invalid := []string{"", "unknown", "REPORTED", "denied", "submitted"}
	for _, s := range invalid {
		if ValidClaimStatuses[s] {
			t.Errorf("ValidClaimStatuses[%q] = true, want false", s)
		}
	}
}

func TestInsurancePolicyAmountsInCents(t *testing.T) {
	p := &InsurancePolicy{
		Name:           "Veranstaltungshaftpflicht",
		CoverageAmount: 500000000, // 5 Mio EUR
		Deductible:     50000,     // 500 EUR
		Premium:        120000,    // 1200 EUR/Jahr
		IsActive:       true,
	}

	if p.CoverageAmount != 500000000 {
		t.Errorf("CoverageAmount = %d, want 500000000", p.CoverageAmount)
	}
	if p.Premium > p.CoverageAmount {
		t.Error("premium should be less than coverage")
	}
}

func TestInsuranceClaimAmounts(t *testing.T) {
	c := &InsuranceClaim{
		DamageAmount: 250000, // 2500 EUR
		ClaimAmount:  200000, // 2000 EUR (minus Selbstbeteiligung)
		Status:       "reported",
	}

	if c.ClaimAmount > c.DamageAmount {
		t.Error("claim amount should not exceed damage amount")
	}
}

func TestApply_FullWorkflowRecordsAmounts(t *testing.T) {
	claim, now := &InsuranceClaim{Status: StatusReported}, time.Now()
	value := func(v int64) *int64 { return &v }
	for _, step := range []Transition{
		{To: StatusAssessed},
		{To: StatusDocumented, Notes: "Fotos liegen vor"},
		{To: StatusRepairApproved},
		{To: StatusClaimSubmitted, Amount: value(200000)},
		{To: StatusClaimApproved, Amount: value(150000)},
		{To: StatusClosed, Amount: value(150000)},
	} {
		from := claim.Status
		event, err := claim.Apply(step, now)
		if err != nil {
			t.Fatalf("%s: %v", step.To, err)
		}
		if event.FromStatus != from || event.ToStatus != step.To || event.Notes != step.Notes {
			t.Fatalf("history entry does not match: %+v", event)
		}
	}
	if claim.ClaimAmount != 200000 || *claim.ApprovedAmount != 150000 || *claim.PaidAmount != 150000 || claim.ResolvedAt == nil {
		t.Fatalf("amounts not recorded: %+v", claim)
	}
}

func TestApply_RejectionNeedsReasonAndCanBeReopened(t *testing.T) {
	for _, from := range []string{StatusReported, StatusAssessed, StatusDocumented, StatusRepairApproved, StatusClaimSubmitted} {
		claim := &InsuranceClaim{Status: from}
		if _, err := claim.Apply(Transition{To: StatusRejected, Notes: " "}, time.Now()); err == nil {
			t.Fatalf("%s: rejection without reason accepted", from)
		}
		if claim.Status != from {
			t.Fatalf("%s: failed transition changed the claim", from)
		}
		if _, err := claim.Apply(Transition{To: StatusRejected, Notes: "Unter Selbstbeteiligung"}, time.Now()); err != nil {
			t.Fatalf("%s: %v", from, err)
		}
		if claim.RejectionReason != "Unter Selbstbeteiligung" || claim.ResolvedAt == nil || !claim.Finished() {
			t.Fatalf("%s: rejection not recorded: %+v", from, claim)
		}
		if _, err := claim.Apply(Transition{To: StatusAssessed, Notes: "Widerspruch"}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if claim.RejectionReason != "" || claim.ResolvedAt != nil {
			t.Fatalf("%s: reopened claim still marked as rejected: %+v", from, claim)
		}
	}
}

func TestApply_RequiresAmounts(t *testing.T) {
	zero, negative := int64(0), int64(-1)
	for _, test := range []struct {
		from string
		step Transition
	}{
		{StatusRepairApproved, Transition{To: StatusClaimSubmitted}},
		{StatusClaimSubmitted, Transition{To: StatusClaimApproved}},
		{StatusClaimSubmitted, Transition{To: StatusClaimApproved, Amount: &zero}},
		{StatusClaimApproved, Transition{To: StatusClosed}},
		{StatusClaimApproved, Transition{To: StatusClosed, Amount: &negative}},
		{StatusReported, Transition{To: StatusAssessed, Amount: &zero}},
	} {
		if _, err := (&InsuranceClaim{Status: test.from}).Apply(test.step, time.Now()); err == nil {
			t.Errorf("%s -> %+v accepted", test.from, test.step)
		}
	}
}

func TestClaimValidate_Dates(t *testing.T) {
	for date, valid := range map[string]bool{"2026-03-10": true, "2026-03-11": false, "10.03.2026": false, "2026-02-30": false} {
		value := date
		claim := &InsuranceClaim{Description: "x", DamageType: "damage", IncidentDate: &value}
		if err := claim.Validate("2026-03-10"); (err == nil) != valid {
			t.Errorf("%s: %v", date, err)
		}
	}
}
