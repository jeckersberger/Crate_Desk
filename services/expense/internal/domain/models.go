package domain

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
	// StatusCancelled ist ein festgeschriebener und danach stornierter Beleg.
	StatusCancelled = "cancelled"
)

type ExpenseCategory struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	Name        string    `json:"name"`
	Code        string    `json:"code"`
	Description string    `json:"description"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
}

// Expense ist ein Beleg. Amount ist der Bruttobetrag in Cent einschließlich Trinkgeld,
// VATRate der Steuersatz in Hundertstel Prozent (1900 = 19 %).
type Expense struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"-"`
	ProjectID     *uuid.UUID `json:"project_id"`
	CategoryID    *uuid.UUID `json:"category_id"`
	ExpenseType   string     `json:"expense_type"`
	Description   string     `json:"description"`
	Amount        int64      `json:"amount"`
	VATRate       int        `json:"vat_rate"`
	VATAmount     int64      `json:"vat_amount"`
	NetAmount     int64      `json:"net_amount"`
	TipAmount     int64      `json:"tip_amount"`
	Currency      string     `json:"currency"`
	ExpenseDate   string     `json:"expense_date"`
	DueDate       string     `json:"due_date"`
	PaymentMethod string     `json:"payment_method"`
	// PaidDate ist der Tag der Zahlung; leer, solange nicht bezahlt wurde.
	PaidDate              string     `json:"paid_date"`
	ReceiptNumber         string     `json:"receipt_number"`
	Vendor                string     `json:"vendor"`
	VendorVATID           string     `json:"vendor_vat_id"`
	VendorIBAN            string     `json:"vendor_iban"`
	BookingAccount        string     `json:"booking_account"`
	EntertainmentLocation string     `json:"entertainment_location"`
	EntertainmentReason   string     `json:"entertainment_reason"`
	EntertainmentGuests   string     `json:"entertainment_guests"`
	Status                string     `json:"status"`
	RejectionReason       string     `json:"rejection_reason"`
	ApprovedBy            *uuid.UUID `json:"approved_by"`
	ApprovedAt            *time.Time `json:"approved_at"`
	CancellationReason    string     `json:"cancellation_reason"`
	CancelledBy           *uuid.UUID `json:"cancelled_by"`
	CancelledAt           *time.Time `json:"cancelled_at"`
	Notes                 string     `json:"notes"`
	// RecurringID verweist auf die Vorlage, aus der die Ausgabe automatisch entstand.
	RecurringID  *uuid.UUID `json:"recurring_id"`
	ReceiptCount int        `json:"receipt_count"`
	// ReviewFields nennt aus dem Beleg gelesene Angaben, die noch niemand bestätigt hat.
	ReviewFields []string   `json:"review_fields"`
	CreatedBy    *uuid.UUID `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// ExpenseReceipt beschreibt eine gespeicherte Belegdatei; der Inhalt wird nur
// über den Download ausgeliefert.
type ExpenseReceipt struct {
	ID         uuid.UUID  `json:"id"`
	ExpenseID  uuid.UUID  `json:"expense_id"`
	TenantID   uuid.UUID  `json:"-"`
	FileName   string     `json:"file_name"`
	FileSize   int        `json:"file_size"`
	MimeType   string     `json:"mime_type"`
	Available  bool       `json:"available"`
	Content    []byte     `json:"-"`
	UploadedBy *uuid.UUID `json:"uploaded_by"`
	CreatedAt  time.Time  `json:"created_at"`
}

type ExpenseFilter struct {
	Page       int
	PerPage    int
	ProjectID  *uuid.UUID
	CategoryID *uuid.UUID
	Status     string
	Query      string
	// Review beschränkt auf Belege mit unbestätigten Angaben.
	Review bool
	From   string
	To     string
}

// Totals sind Beträge in Cent.
type Totals struct {
	Gross int64 `json:"gross"`
	Net   int64 `json:"net"`
	VAT   int64 `json:"vat"`
	Count int64 `json:"count"`
}

type MonthTotals struct {
	Month string `json:"month"`
	Totals
}

type CategoryTotals struct {
	CategoryID *uuid.UUID `json:"category_id"`
	Name       string     `json:"name"`
	Totals
}

// ExpenseSummary fasst alle weder abgelehnten noch stornierten Belege eines Zeitraums zusammen.
type ExpenseSummary struct {
	From string `json:"from"`
	To   string `json:"to"`
	Totals
	Months     []MonthTotals    `json:"months"`
	Categories []CategoryTotals `json:"categories"`
}

// Budget represents a spending limit for a given scope and period.
type Budget struct {
	ID                uuid.UUID `json:"id"`
	TenantID          uuid.UUID `json:"tenant_id"`
	Name              string    `json:"name"`
	ScopeType         string    `json:"scope_type"`
	ScopeID           uuid.UUID `json:"scope_id,omitempty"`
	PeriodType        string    `json:"period_type"`
	Amount            int64     `json:"amount"`
	AlertThresholdPct int       `json:"alert_threshold_pct"`
	IsActive          bool      `json:"is_active"`
	CreatedAt         time.Time `json:"created_at"`
	SpentAmount       int64     `json:"spent_amount"`
}

// RecurringExpenseFilter holds optional criteria for listing recurring expenses.
type RecurringExpenseFilter struct {
	Page    int
	PerPage int
}

// BudgetFilter holds optional criteria for listing budgets.
type BudgetFilter struct {
	Page    int
	PerPage int
}
