package domain

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

func dates(t *testing.T, frequency, start, today string) (list []string, next string) {
	t.Helper()
	rec := &RecurringExpense{ID: uuid.New(), Name: "Miete", Amount: 11900, VATRate: 1900, PaymentMethod: "bank_transfer", Frequency: frequency, IsActive: true}
	if err := rec.Reschedule(start, today); err != nil {
		t.Fatal(err)
	}
	due, err := rec.TakeDue(today)
	if err != nil {
		t.Fatal(err)
	}
	for _, expense := range due {
		if expense.Status != StatusPending || expense.NetAmount != 10000 || expense.VATAmount != 1900 || *expense.RecurringID != rec.ID {
			t.Fatalf("Ausgabe: %+v", expense)
		}
		list = append(list, expense.ExpenseDate)
	}
	return list, rec.NextDate
}

func TestTermsKeepTheWantedDay(t *testing.T) {
	for _, test := range []struct {
		frequency, start, today string
		want                    []string
		next                    string
	}{
		{"monthly", "2026-01-31", "2026-04-30", []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30"}, "2026-05-31"},
		{"monthly", "2027-12-31", "2028-02-29", []string{"2027-12-31", "2028-01-31", "2028-02-29"}, "2028-03-31"},
		{"weekly", "2026-12-24", "2027-01-01", []string{"2026-12-24", "2026-12-31"}, "2027-01-07"},
		{"quarterly", "2026-11-30", "2027-03-01", []string{"2026-11-30", "2027-02-28"}, "2027-05-30"},
		{"half_yearly", "2026-08-31", "2027-02-28", []string{"2026-08-31", "2027-02-28"}, "2027-08-31"},
		{"yearly", "2028-02-29", "2029-02-27", []string{"2028-02-29"}, "2029-02-28"},
		{"monthly", "2026-05-02", "2026-05-01", nil, "2026-05-02"},
	} {
		if list, next := dates(t, test.frequency, test.start, test.today); !slices.Equal(list, test.want) || next != test.next {
			t.Errorf("%s ab %s: %v, danach %s", test.frequency, test.start, list, next)
		}
	}
}

func TestPauseSkipsTerms(t *testing.T) {
	rec := &RecurringExpense{Frequency: "monthly", NextDate: "2026-01-31", AnchorDay: 31}
	if due, err := rec.TakeDue("2026-06-15"); err != nil || due != nil {
		t.Fatalf("pausiert: %v %v", due, err)
	}
	if rec.Skip("2026-06-15"); rec.NextDate != "2026-06-30" {
		t.Fatal(rec.NextDate)
	}
}

func TestBudgetPeriods(t *testing.T) {
	for period, want := range map[string][2]string{"monthly": {"2026-12-01", "2027-01-01"}, "quarterly": {"2026-10-01", "2027-01-01"}, "yearly": {"2026-01-01", "2027-01-01"}} {
		if from, until := (&Budget{PeriodType: period}).Period("2026-12-29"); from != want[0] || until != want[1] {
			t.Errorf("%s: %s bis %s", period, from, until)
		}
	}
}
