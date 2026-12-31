package domain

import (
	"time"

	"github.com/google/uuid"
)

const (
	InvoiceTypeInvoice    = "invoice"
	InvoiceTypePartial    = "partial"
	InvoiceTypeAdvance    = "advance"
	InvoiceTypeCreditNote = "credit_note"
	InvoiceTypeReversal   = "reversal"
	InvoiceTypeProforma   = "proforma"
	InvoiceTypeFinal      = "final" // Schlussrechnung
)

const (
	StatusDraft       = "draft"
	StatusFinalized   = "finalized"
	StatusSent        = "sent"
	StatusPartialPaid = "partial_paid"
	StatusPaid        = "paid"
	StatusOverdue     = "overdue"
	StatusCancelled   = "cancelled"
)

type Invoice struct {
	ID                 uuid.UUID  `json:"id"`
	TenantID           uuid.UUID  `json:"tenant_id"`
	InvoiceNumber      string     `json:"invoice_number"`
	InvoiceType        string     `json:"invoice_type"`
	Status             string     `json:"status"`
	CustomerName       string     `json:"customer_name"`
	CustomerEmail      string     `json:"customer_email"`
	CustomerAddress    string     `json:"customer_address"`
	InvoiceDate        string     `json:"invoice_date"`
	DueDate            string     `json:"due_date"`
	VatRate            int64      `json:"vat_rate"`
	Kleinunternehmer   bool       `json:"kleinunternehmer"`
	TotalNet           int64      `json:"total_net"`
	TotalVat           int64      `json:"total_vat"`
	TotalGross         int64      `json:"total_gross"`
	AmountPaid         int64      `json:"amount_paid"`
	AmountCredited     int64      `json:"amount_credited"` // abgeschlossene Gutschriften zu dieser Rechnung
	Notes              string     `json:"notes"`
	Hash               string     `json:"hash"`
	PreviousHash       string     `json:"previous_hash"`
	FinalizedAt        *time.Time `json:"finalized_at,omitempty"`
	IssuerTaxNumber    string     `json:"issuer_tax_number,omitempty"`
	IssuerVatID        string     `json:"issuer_vat_id,omitempty"`
	PerformanceDate    string     `json:"performance_date,omitempty"`
	CustomerVatID      string     `json:"customer_vat_id,omitempty"`
	IsReverseCharge    bool       `json:"is_reverse_charge"`
	OriginalInvoiceID  *uuid.UUID `json:"original_invoice_id,omitempty"`
	CancellationReason string     `json:"cancellation_reason,omitempty"`
	ReversalInvoiceID  *uuid.UUID `json:"reversal_invoice_id,omitempty"` // berechnet
	PartialPercentage  *int       `json:"partial_percentage,omitempty"`
	ProjectID          *uuid.UUID `json:"project_id,omitempty"`
	CustomerID         *uuid.UUID `json:"customer_id,omitempty"`
	QuoteID            *uuid.UUID `json:"quote_id,omitempty"`
	DiscountPct        int64      `json:"discount_pct"` // Basispunkte
	SentAt             *time.Time `json:"sent_at,omitempty"`
	Issuer             *Issuer    `json:"-"`
	// Deductions sind die Abzüge einer Schlussrechnung; total_* ist der Rest danach.
	Deductions []Deduction `json:"deductions,omitempty"`

	CashDiscount
	AmountDiscounted int64 `json:"amount_discounted"` // bei Zahlungen gewährtes Skonto

	EInvoiceData
	TaxNote     string `json:"tax_note"` // beim Abschluss festgeschrieben
	EInvoiceXML []byte `json:"-"`        // nur beim Abschluss gesetzt

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Issuer sind die Firmendaten zum Zeitpunkt des Abschlusses. Sie werden mit dem
// Beleg gespeichert, damit das PDF später unverändert erzeugt werden kann.
type Issuer struct {
	Name             string `json:"name"`
	Street           string `json:"street"`
	Zip              string `json:"zip"`
	City             string `json:"city"`
	Country          string `json:"country"`
	Phone            string `json:"phone"`
	Email            string `json:"email"`
	TaxNumber        string `json:"tax_number"`
	VatID            string `json:"vat_id"`
	TradeRegister    string `json:"trade_register"`
	ManagingDirector string `json:"managing_director"`
	AccountHolder    string `json:"account_holder"`
	IBAN             string `json:"iban"`
	BIC              string `json:"bic"`
	BankName         string `json:"bank_name"`

	// Ansprechpartner und elektronische Adresse für die E-Rechnung
	ContactName             string `json:"contact_name,omitempty"`
	ContactPhone            string `json:"contact_phone,omitempty"`
	ContactEmail            string `json:"contact_email,omitempty"`
	ElectronicAddress       string `json:"electronic_address,omitempty"`
	ElectronicAddressScheme string `json:"electronic_address_scheme,omitempty"`

	Terms string `json:"terms,omitempty"` // AGB, gedruckt auf Angeboten

	// SmallBusiness ist die aktuelle Einstellung nach § 19 UStG, nicht Teil der festgeschriebenen Firmendaten.
	SmallBusiness bool `json:"-"`
}

type InvoiceItem struct {
	Usage
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	InvoiceID   uuid.UUID `json:"invoice_id"`
	Description string    `json:"description"`
	Quantity    Quantity  `json:"quantity"`
	Unit        string    `json:"unit"`
	UnitPrice   int64     `json:"unit_price"`
	VatRate     int64     `json:"vat_rate"`
	DiscountPct int64     `json:"discount_pct"` // basis points (e.g. 1000 = 10%)
	Position    int       `json:"position"`
	// EquipmentID ordnet den Umsatz dem Gerät zu; steht nicht auf dem Beleg.
	EquipmentID *uuid.UUID `json:"equipment_id"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type Payment struct {
	ID            uuid.UUID `json:"id"`
	TenantID      uuid.UUID `json:"tenant_id"`
	InvoiceID     uuid.UUID `json:"invoice_id"`
	Amount        int64     `json:"amount"`
	PaymentDate   string    `json:"payment_date"`
	PaymentMethod string    `json:"payment_method"`
	Reference     string    `json:"reference"`
	CreatedAt     time.Time `json:"created_at"`
	// ReversesPaymentID verweist bei einer Gegenbuchung auf die ausgebuchte Zahlung.
	ReversesPaymentID *uuid.UUID `json:"reverses_payment_id,omitempty"`
	// Reversed meldet, dass es zu dieser Zahlung eine Gegenbuchung gibt.
	Reversed          bool       `json:"reversed"`
	BankTransactionID *uuid.UUID `json:"-"`
	// Discount ist das mit der Zahlung gewährte Skonto (brutto), DiscountVat die Umsatzsteuer darin.
	Discount    int64 `json:"discount"`
	DiscountVat int64 `json:"discount_vat"`
}

// PaymentEntry ist eine Zahlung mit den Angaben der Rechnung für die Jahresübersicht.
type PaymentEntry struct {
	Payment
	InvoiceNumber string `json:"invoice_number"`
	InvoiceType   string `json:"invoice_type"`
	CustomerName  string `json:"customer_name"`
}

type NumberSequence struct {
	ID         uuid.UUID `json:"id"`
	TenantID   uuid.UUID `json:"tenant_id"`
	Prefix     string    `json:"prefix"`
	Year       int       `json:"year"`
	LastNumber int64     `json:"last_number"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// InvoiceFilter schränkt Rechnungslisten ein. Status kennt neben den
// gespeicherten Werten "open" (offene Forderungen) und "overdue" (offen und fällig).
type InvoiceFilter struct {
	Page       int        `json:"page"`
	PerPage    int        `json:"per_page"`
	Status     string     `json:"status,omitempty"`
	ProjectID  *uuid.UUID `json:"project_id,omitempty"`
	CustomerID *uuid.UUID `json:"customer_id,omitempty"`
	Query      string     `json:"q,omitempty"`
	From       string     `json:"from,omitempty"`
	To         string     `json:"to,omitempty"`
	Today      string     `json:"-"`
}

// StatsFilter begrenzt die Auswertung auf Zeitraum und Projekt.
type StatsFilter struct {
	From      string
	To        string
	Today     string
	ProjectID *uuid.UUID
}

// InvoiceStats sind Summen in Cent. Stornos heben ihre Ursprungsrechnung auf.
type InvoiceStats struct {
	From          string         `json:"from"`
	To            string         `json:"to"`
	InvoicedNet   int64          `json:"invoiced_net"`
	InvoicedVat   int64          `json:"invoiced_vat"`
	InvoicedGross int64          `json:"invoiced_gross"`
	Received      int64          `json:"received"`
	DiscountNet   int64          `json:"discount_net"` // gewährtes Skonto nach Zahltag
	DiscountVat   int64          `json:"discount_vat"`
	OpenAmount    int64          `json:"open_amount"`
	OpenCount     int64          `json:"open_count"`
	OverdueAmount int64          `json:"overdue_amount"`
	OverdueCount  int64          `json:"overdue_count"`
	Months        []InvoiceMonth `json:"months"`
}

// InvoiceMonth ist eine Monatszeile der Auswertung.
type InvoiceMonth struct {
	Month    string `json:"month"` // YYYY-MM
	Net      int64  `json:"net"`
	Vat      int64  `json:"vat"`
	Gross    int64  `json:"gross"`
	Received int64  `json:"received"`

	DiscountNet int64 `json:"discount_net"`
	DiscountVat int64 `json:"discount_vat"`
}

// ---------------------------------------------------------------------------
// Quote (Angebot) domain
// ---------------------------------------------------------------------------

const (
	QuoteStatusDraft     = "draft"
	QuoteStatusSent      = "sent"
	QuoteStatusAccepted  = "accepted"
	QuoteStatusDeclined  = "declined"
	QuoteStatusExpired   = "expired"
	QuoteStatusCancelled = "cancelled"
)

type Quote struct {
	ID               uuid.UUID  `json:"id"`
	TenantID         uuid.UUID  `json:"tenant_id"`
	QuoteNumber      string     `json:"quote_number"`
	Status           string     `json:"status"`
	CustomerName     string     `json:"customer_name"`
	CustomerEmail    string     `json:"customer_email"`
	CustomerAddress  string     `json:"customer_address"`
	ProjectID        *uuid.UUID `json:"project_id,omitempty"`
	Subject          string     `json:"subject"`
	IntroText        string     `json:"intro_text"`
	OutroText        string     `json:"outro_text"`
	QuoteDate        string     `json:"quote_date"`
	ValidUntil       string     `json:"valid_until"`
	VatRate          int64      `json:"vat_rate"`
	Kleinunternehmer bool       `json:"kleinunternehmer"`
	TotalNet         int64      `json:"total_net"`
	TotalVat         int64      `json:"total_vat"`
	TotalGross       int64      `json:"total_gross"`
	PaymentTermsDays int        `json:"payment_terms_days"`
	DiscountPct      int64      `json:"discount_pct"` // Basispunkte
	CashDiscount
	Deposit                 int64      `json:"deposit"` // verlangte Kaution, nicht im Gesamtbetrag
	Notes                   string     `json:"notes"`
	Language                string     `json:"language"` // Sprache von PDF, E-Mail und Kundenansicht
	CustomerID              *uuid.UUID `json:"customer_id,omitempty"`
	ShopOrderID             *uuid.UUID `json:"-"` // Bestellung im Webshop, nur beim Anlegen
	Issuer                  *Issuer    `json:"-"`
	ConvertedInvoiceID      *uuid.UUID `json:"converted_invoice_id,omitempty"`
	PublicToken             string     `json:"public_token,omitempty"`
	CustomerResponse        string     `json:"customer_response,omitempty"`
	CustomerResponseMessage string     `json:"customer_response_message,omitempty"`
	CustomerResponseAt      *time.Time `json:"customer_response_at,omitempty"`
	CreatedAt               time.Time  `json:"created_at"`
	UpdatedAt               time.Time  `json:"updated_at"`
}

// Kinds of an ArticleRef.
const (
	ArticleDevice = "device"
	ArticleType   = "type"
	ArticleSet    = "set"
)

// ArticleRef names what a quote position rents: a device, any items of a type,
// or a set. The concrete items are chosen when the project is created.
type ArticleRef struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
}

func (a *ArticleRef) Valid() bool {
	return a == nil || a.ID != uuid.Nil && (a.Kind == ArticleDevice || a.Kind == ArticleType || a.Kind == ArticleSet)
}

type QuoteItem struct {
	Usage
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	QuoteID     uuid.UUID `json:"quote_id"`
	Description string    `json:"description"`
	Quantity    Quantity  `json:"quantity"`
	Unit        string    `json:"unit"`
	UnitPrice   int64     `json:"unit_price"`
	VatRate     int64     `json:"vat_rate"`
	DiscountPct int64     `json:"discount_pct"` // Basispunkte
	Position    int       `json:"position"`
	// EquipmentID ordnet den Umsatz dem Gerät zu; steht nicht auf dem Beleg.
	EquipmentID *uuid.UUID `json:"equipment_id"`
	// Article ist der angebotene Artikel, aus dem das Projekt seine Geräte bekommt.
	Article   *ArticleRef `json:"article,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

type QuoteFilter struct {
	Page       int
	PerPage    int
	Status     string
	ProjectID  *uuid.UUID
	CustomerID *uuid.UUID
	Query      string
}

// ---------------------------------------------------------------------------
// Dunning (Mahnwesen) domain
// ---------------------------------------------------------------------------

const (
	DunningLevelReminder = "reminder"
	DunningLevelDunning1 = "dunning_1"
	DunningLevelDunning2 = "dunning_2"
	DunningLevelDunning3 = "dunning_3"
)

const (
	DunningStatusPending   = "pending"
	DunningStatusSent      = "sent"
	DunningStatusCancelled = "cancelled"
)

type DunningEntry struct {
	ID        uuid.UUID  `json:"id"`
	TenantID  uuid.UUID  `json:"tenant_id"`
	InvoiceID uuid.UUID  `json:"invoice_id"`
	Level     string     `json:"level"`
	FeeCents  int64      `json:"fee_cents"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	Status    string     `json:"status"`
	Notes     string     `json:"notes"`
	Delivery  string     `json:"delivery,omitempty"` // email oder manual
	SentTo    string     `json:"sent_to,omitempty"`
	CreatedAt time.Time  `json:"created_at"`

	// Für die Liste vorgemerkter Mahnungen aus der Rechnung ergänzt.
	InvoiceNumber string `json:"invoice_number,omitempty"`
	CustomerName  string `json:"customer_name,omitempty"`
	CustomerEmail string `json:"customer_email,omitempty"`
	Remaining     int64  `json:"remaining,omitempty"`
}

type DunningConfig struct {
	ID           uuid.UUID `json:"id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	ReminderDays int       `json:"reminder_days"`
	Dunning1Days int       `json:"dunning1_days"`
	Dunning2Days int       `json:"dunning2_days"`
	ReminderFee  int64     `json:"reminder_fee"`
	Dunning1Fee  int64     `json:"dunning1_fee"`
	Dunning2Fee  int64     `json:"dunning2_fee"`
	AutoSend     bool      `json:"auto_send"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// OverdueInvoice wraps an invoice with its suggested dunning level and fee.
type OverdueInvoice struct {
	Invoice        *Invoice `json:"invoice"`
	DaysOverdue    int      `json:"days_overdue"`
	SuggestedLevel string   `json:"suggested_level"`
	SuggestedFee   int64    `json:"suggested_fee"`
	LastLevel      string   `json:"last_level,omitempty"`
	HasPending     bool     `json:"has_pending"`
}

// Zustellarten einer Mahnung.
const (
	DeliveryEmail  = "email"
	DeliveryManual = "manual"
)

// ---------------------------------------------------------------------------
// Bank Transaction domain
// ---------------------------------------------------------------------------

type BankTransaction struct {
	ID               uuid.UUID  `json:"id"`
	TenantID         uuid.UUID  `json:"tenant_id"`
	BookingDate      string     `json:"booking_date"`
	ValueDate        string     `json:"value_date"`
	Amount           int64      `json:"amount"`
	Currency         string     `json:"currency"`
	Reference        string     `json:"reference"`
	CounterpartyName string     `json:"counterparty_name"`
	CounterpartyIBAN string     `json:"counterparty_iban"`
	MatchedInvoiceID *uuid.UUID `json:"matched_invoice_id,omitempty"`
	MatchConfidence  string     `json:"match_confidence"`
	ImportSource     string     `json:"import_source"`
	ImportBatchID    *uuid.UUID `json:"import_batch_id,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	Fingerprint      string     `json:"-"`

	// Aus der zugeordneten Rechnung ergänzt.
	MatchedInvoiceNumber string `json:"matched_invoice_number,omitempty"`
	MatchedCustomerName  string `json:"matched_customer_name,omitempty"`
}

// MatchConfirmed kennzeichnet eine bestätigte Zuordnung mit gebuchter Zahlung.
const MatchConfirmed = "confirmed"
