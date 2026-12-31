package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// monthsPerTerm nennt den Abstand der Termine; wöchentlich rechnet in Tagen.
var monthsPerTerm = map[string]int{"weekly": 0, "monthly": 1, "quarterly": 3, "half_yearly": 6, "yearly": 12}

// RecurringExpense ist die Vorlage, aus der zu jedem Termin eine Ausgabe zur Prüfung entsteht.
type RecurringExpense struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"-"`
	Name          string     `json:"name"`
	CategoryID    *uuid.UUID `json:"category_id"`
	Amount        int64      `json:"amount"`
	VATRate       int        `json:"vat_rate"`
	Vendor        string     `json:"vendor"`
	PaymentMethod string     `json:"payment_method"`
	Frequency     string     `json:"frequency"`
	NextDate      string     `json:"next_date"`
	// AnchorDay ist der gewünschte Monatstag, auch wenn ein kurzer Monat ihn nicht hat.
	AnchorDay int       `json:"-"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

// Validate bereinigt und prüft die Vorlage wie die Ausgabe, die aus ihr entsteht.
func (r *RecurringExpense) Validate() error {
	r.Name, r.Vendor = strings.TrimSpace(r.Name), strings.TrimSpace(r.Vendor)
	if r.Name == "" {
		return Invalid("Bitte einen Namen angeben.")
	}
	if _, known := monthsPerTerm[r.Frequency]; !known {
		return Invalid("Bitte wöchentlich, monatlich, vierteljährlich, halbjährlich oder jährlich wählen.")
	}
	if !ValidDate(r.NextDate) {
		return Invalid("Bitte den nächsten Termin angeben.")
	}
	return r.expense().Normalize()
}

// Reschedule legt den nächsten Termin fest. Nachgeholt wird höchstens ein Jahr.
func (r *RecurringExpense) Reschedule(date, today string) error {
	parsed, err := time.Parse(dateLayout, date)
	if err != nil || !ValidDate(date) {
		return Invalid("Bitte den nächsten Termin angeben.")
	}
	now, err := time.Parse(dateLayout, today)
	if err != nil {
		return err
	}
	if parsed.Before(now.AddDate(-1, 0, 0)) {
		return Invalid("Der nächste Termin darf höchstens ein Jahr zurückliegen.")
	}
	r.NextDate, r.AnchorDay = date, parsed.Day()
	return nil
}

// Skip überspringt die Termine einer Pause.
func (r *RecurringExpense) Skip(today string) {
	for r.NextDate < today {
		r.advance()
	}
}

// TakeDue liefert je fälligem Termin eine Ausgabe und rückt den nächsten Termin weiter.
func (r *RecurringExpense) TakeDue(today string) ([]*Expense, error) {
	var due []*Expense
	for r.IsActive && r.NextDate <= today {
		expense := r.expense()
		if err := expense.Normalize(); err != nil {
			return nil, err
		}
		due = append(due, expense)
		r.advance()
	}
	return due, nil
}

func (r *RecurringExpense) expense() *Expense {
	id := r.ID
	return &Expense{ID: uuid.New(), TenantID: r.TenantID, CategoryID: r.CategoryID, ExpenseType: TypeInvoice, Description: r.Name, Vendor: r.Vendor,
		Amount: r.Amount, VATRate: r.VATRate, Currency: "EUR", ExpenseDate: r.NextDate, PaymentMethod: r.PaymentMethod, Status: StatusPending, RecurringID: &id}
}

func (r *RecurringExpense) advance() {
	current, _ := time.Parse(dateLayout, r.NextDate)
	next := current.AddDate(0, 0, 7)
	if months := monthsPerTerm[r.Frequency]; months > 0 {
		first := time.Date(current.Year(), current.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
		next = first.AddDate(0, 0, min(max(r.AnchorDay, 1), first.AddDate(0, 1, -1).Day())-1)
	}
	r.NextDate = next.Format(dateLayout)
}

var (
	budgetScopes  = []string{"global", "category", "project"}
	budgetPeriods = []string{"monthly", "quarterly", "yearly"}
)

// Validate prüft Bezug, Zeitraum und Warnschwelle eines Budgets.
func (b *Budget) Validate() error {
	switch {
	case !slices.Contains(budgetScopes, b.ScopeType) || b.ScopeType != "global" && b.ScopeID == uuid.Nil:
		return Invalid("Bitte wählen, wofür das Budget gilt.")
	case !slices.Contains(budgetPeriods, b.PeriodType):
		return Invalid("Bitte monatlich, vierteljährlich oder jährlich wählen.")
	case b.AlertThresholdPct < 1 || b.AlertThresholdPct > 100:
		return Invalid("Die Warnschwelle muss zwischen 1 und 100 % liegen.")
	}
	return nil
}

// Period liefert den ersten Tag des laufenden und des folgenden Zeitraums.
func (b *Budget) Period(today string) (from, until string) {
	now, _ := time.Parse(dateLayout, today)
	month, months := now.Month(), 1
	switch b.PeriodType {
	case "quarterly":
		month, months = (now.Month()-1)/3*3+1, 3
	case "yearly":
		month, months = 1, 12
	}
	start := time.Date(now.Year(), month, 1, 0, 0, 0, 0, time.UTC)
	return start.Format(dateLayout), start.AddDate(0, months, 0).Format(dateLayout)
}
