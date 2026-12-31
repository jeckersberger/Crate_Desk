package domain

import "testing"

func TestCalculateTotalsPerRate(t *testing.T) {
	lines := []Line{{Whole(3), 333, 0, 1900}, {Whole(1), 999, 1000, 1900}, {Whole(2), 105, 0, 700}}
	// 19 %: 999 + 899 (899,1) = 1898, Steuer 360,62 -> 361; 7 %: 210, Steuer 14,7 -> 15
	totals := CalculateTotals(lines, 0, false)
	if totals.Net != 2108 || totals.Vat != 376 || totals.Gross != 2484 || len(totals.Groups) != 2 || totals.Groups[0].Rate != 1900 {
		t.Fatalf("%+v", totals)
	}
	if free := CalculateTotals(lines, 0, true); free.Vat != 0 || free.Net != 2108 || len(free.Groups) != 1 {
		t.Fatalf("steuerfrei: %+v", free)
	}
	// Ein Storno muss jeden Betrag exakt aufheben, auch mit Rabatt.
	for discount := int64(0); discount <= BasisPoints; discount += 333 {
		positive := CalculateTotals(lines, discount, false)
		negated := make([]Line, len(lines))
		for i, line := range lines {
			negated[i] = line
			negated[i].Quantity = line.Quantity.Negated()
		}
		if negative := CalculateTotals(negated, discount, false); negative.Net != -positive.Net || negative.Vat != -positive.Vat {
			t.Fatalf("Rabatt %d: %+v und %+v", discount, positive, negative)
		}
	}
}

func TestDunningSteps(t *testing.T) {
	config := DunningConfig{ReminderDays: 7, Dunning1Days: 14, Dunning2Days: 28}
	for _, test := range []struct {
		level         string
		overdue, last int
		want          bool
	}{
		{DunningLevelReminder, 6, -1, false}, {DunningLevelReminder, 7, -1, true},
		{DunningLevelDunning1, 100, 6, false}, {DunningLevelDunning1, 100, 7, true},
		{DunningLevelDunning2, 27, 20, false}, {DunningLevelDunning2, 28, 14, true}, {DunningLevelDunning3, 42, 14, true},
	} {
		if got := config.Due(test.level, test.overdue, test.last); got != test.want {
			t.Errorf("%+v ergab %v", test, got)
		}
	}
}

func TestQuoteTransitions(t *testing.T) {
	quote := &Quote{Status: QuoteStatusAccepted}
	if quote.CanTransition(QuoteStatusDraft) || !quote.CanTransition(QuoteStatusCancelled) {
		t.Error("angenommene Angebote dürfen nur storniert werden")
	}
	if (&Quote{Status: QuoteStatusDraft}).CanTransition(QuoteStatusAccepted) {
		t.Error("ein Entwurf kann nicht angenommen werden")
	}
}
