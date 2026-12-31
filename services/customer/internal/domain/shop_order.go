package domain

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// States of an order. Quoted and confirming are still open for the company.
const (
	ShopOpen       = "open"
	ShopQuoted     = "quoted"
	ShopConfirming = "confirming"
	ShopConfirmed  = "confirmed"
	ShopRejected   = "rejected"
	ShopCancelled  = "cancelled"
)

const (
	ShopPickup   = "pickup"
	ShopDelivery = "delivery"
)

const (
	ShopMailReceived  = "received"
	ShopMailConfirmed = "confirmed"
	ShopMailRejected  = "rejected"
)

const (
	MaxShopLines    = 50
	MaxShopQuantity = 1000
	// Limits against flooding; both count orders that are still open.
	MaxOpenPerEmail   = 5
	MaxOpenPerCompany = 300
	maxShopMessage    = 4000
)

// ShopContactDetails is what a customer enters at the checkout.
type ShopContactDetails struct {
	Name           string `json:"name"`
	Company        string `json:"company"`
	Email          string `json:"email"`
	Phone          string `json:"phone"`
	Street         string `json:"street"`
	Zip            string `json:"zip"`
	City           string `json:"city"`
	Country        string `json:"country"`
	Fulfilment     string `json:"fulfilment"`
	DeliveryStreet string `json:"delivery_street"`
	DeliveryZip    string `json:"delivery_zip"`
	DeliveryCity   string `json:"delivery_city"`
	Remark         string `json:"remark"`
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func (d *ShopContactDetails) Normalize() error {
	if err := tidy([]textField{
		{"Der Name", &d.Name, 150}, {"Die Firma", &d.Company, 200}, {"Die E-Mail-Adresse", &d.Email, 255}, {"Die Telefonnummer", &d.Phone, 50},
		{"Die Straße", &d.Street, 200}, {"Die Postleitzahl", &d.Zip, 20}, {"Der Ort", &d.City, 100}, {"Das Land", &d.Country, 2},
		{"Die Lieferstraße", &d.DeliveryStreet, 200}, {"Die Postleitzahl der Lieferung", &d.DeliveryZip, 20}, {"Der Lieferort", &d.DeliveryCity, 100},
		{"Die Bemerkung", &d.Remark, 2000},
	}); err != nil {
		return err
	}
	for _, value := range []*string{&d.Name, &d.Company, &d.Email, &d.Phone, &d.Street, &d.Zip, &d.City, &d.DeliveryStreet, &d.DeliveryZip, &d.DeliveryCity} {
		if strings.ContainsFunc(*value, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return invalid("Die Angaben enthalten ungültige Zeichen")
		}
	}
	if d.Country == "" {
		d.Country = "DE"
	}
	for _, field := range []struct{ text, value string }{
		{"Bitte Ihren Namen angeben", d.Name}, {"Bitte Ihre E-Mail-Adresse angeben", d.Email}, {"Bitte Ihre Telefonnummer angeben", d.Phone},
		{"Bitte Straße und Hausnummer angeben", d.Street}, {"Bitte die Postleitzahl angeben", d.Zip}, {"Bitte den Ort angeben", d.City},
	} {
		if field.value == "" {
			return invalid(field.text)
		}
	}
	if !countryCode.MatchString(d.Country) {
		return invalid("Bitte ein Land auswählen")
	}
	if err := validEmail(d.Email); err != nil {
		return err
	}
	switch d.Fulfilment {
	case ShopPickup:
		d.DeliveryStreet, d.DeliveryZip, d.DeliveryCity = "", "", ""
	case ShopDelivery:
		if d.DeliveryStreet == "" || d.DeliveryZip == "" || d.DeliveryCity == "" {
			return invalid("Bitte die vollständige Lieferadresse angeben")
		}
	default:
		return invalid("Bitte Abholung oder Lieferung wählen")
	}
	return nil
}

// ShopOrder as staff sees it.
type ShopOrder struct {
	ID       uuid.UUID `json:"id"`
	TenantID uuid.UUID `json:"-"`
	Number   string    `json:"number"`
	// Operation makes sending repeatable, Token opens the status page. Neither
	// leaves the service with the order itself.
	Operation uuid.UUID `json:"-"`
	Token     string    `json:"-"`
	Status    string    `json:"status"`
	Mode      string    `json:"mode"`
	// Language is the one the customer has used in the shop.
	Language string `json:"language"`
	ShopContactDetails
	StartsAt         time.Time `json:"starts_at"`
	EndsAt           time.Time `json:"ends_at"`
	Days             int       `json:"days"`
	PricesShown      bool      `json:"prices_shown"`
	Kleinunternehmer bool      `json:"kleinunternehmer"`
	VatRate          int64     `json:"vat_rate"`
	TotalNet         int64     `json:"total_net"`
	TotalVat         int64     `json:"total_vat"`
	TotalGross       int64     `json:"total_gross"`
	// DeliveryNet is part of the totals; nil when nothing is delivered or the price is still open.
	DeliveryNet     *int64          `json:"delivery_net"`
	DeliveryKm      *int            `json:"delivery_km"`
	TermsText       string          `json:"terms_text,omitempty"`
	TermsAcceptedAt *time.Time      `json:"terms_accepted_at"`
	Message         string          `json:"message"`
	InternalNote    string          `json:"internal_note"`
	CustomerID      *uuid.UUID      `json:"customer_id"`
	QuoteID         *uuid.UUID      `json:"quote_id"`
	QuoteNumber     string          `json:"quote_number"`
	ProjectID       *uuid.UUID      `json:"project_id"`
	CreatedAt       time.Time       `json:"created_at"`
	ClosedAt        *time.Time      `json:"closed_at"`
	AnonymizedAt    *time.Time      `json:"anonymized_at"`
	Items           []ShopOrderItem `json:"items"`
}

type ShopOrderItem struct {
	ShopLine
	ShopUsage
	Name         string        `json:"name"`
	Unit         string        `json:"unit"`
	UnitPriceNet *int64        `json:"unit_price_net"`
	Included     []ShopContent `json:"included"`
}

// Pending reports whether the company still has to decide.
func (o *ShopOrder) Pending() bool {
	return o.Status == ShopOpen || o.Status == ShopQuoted || o.Status == ShopConfirming
}

// FullyPriced reports whether every position has a price.
func (o *ShopOrder) FullyPriced() bool {
	for _, item := range o.Items {
		if item.UnitPriceNet == nil {
			return false
		}
	}
	return true
}

// Lines repeats the ordered positions for a new calculation.
func (o *ShopOrder) Lines() []ShopLine {
	lines := make([]ShopLine, len(o.Items))
	for i, item := range o.Items {
		lines[i] = item.ShopLine
	}
	return lines
}

// NormalizeShopMessage checks a text for the customer or an internal note.
func NormalizeShopMessage(label string, text *string) error {
	return tidy([]textField{{label, text, maxShopMessage}})
}

// ShopOrderFilter selects one of the groups open, confirmed, rejected, cancelled or all.
type ShopOrderFilter struct {
	Group   string
	Page    int
	PerPage int
}

func (f *ShopOrderFilter) Normalize() error {
	switch f.Group {
	case "", ShopOpen, ShopConfirmed, ShopRejected, ShopCancelled:
	default:
		return invalid("Diesen Filter gibt es nicht")
	}
	if f.Page > maxPage {
		return invalid("Seitenzahl ist zu groß")
	}
	return nil
}

// ShopAcceptance starts or continues the way from an order to quote and project.
type ShopAcceptance struct {
	Tenant, Order, Actor uuid.UUID
	Confirm              bool // straight to a confirmed project instead of a draft quote
	// NewCustomer is created with the order; otherwise CustomerID names an existing one.
	NewCustomer *Customer
	NewContact  *Contact
	CustomerID  *uuid.UUID
}

type ShopQuotePosition struct {
	Description string      `json:"description"`
	Quantity    json.Number `json:"quantity"`
	Unit        string      `json:"unit"`
	UnitPrice   int64       `json:"unit_price"`
	EquipmentID *uuid.UUID  `json:"equipment_id"`
	Article     *ShopRef    `json:"article,omitempty"`
	// Section and what follows only shape the quote; the project does not read them.
	Section      string      `json:"section,omitempty"`
	Category     string      `json:"category,omitempty"`
	Contents     string      `json:"contents,omitempty"`
	Duration     json.Number `json:"duration,omitempty"`
	DurationUnit string      `json:"duration_unit,omitempty"`
	DurationRate int64       `json:"duration_rate,omitempty"`
}

type ShopQuoteDraft struct {
	ShopOrderID      uuid.UUID           `json:"shop_order_id"`
	CustomerID       *uuid.UUID          `json:"customer_id"`
	CustomerName     string              `json:"customer_name"`
	CustomerEmail    string              `json:"customer_email"`
	CustomerAddress  string              `json:"customer_address"`
	Subject          string              `json:"subject"`
	Kleinunternehmer bool                `json:"kleinunternehmer"`
	Language         string              `json:"language"`
	Notes            string              `json:"notes"`
	Items            []ShopQuotePosition `json:"items"`
}

type ShopProjectDraft struct {
	QuoteID      uuid.UUID           `json:"quote_id"`
	QuoteNumber  string              `json:"quote_number"`
	CustomerID   *uuid.UUID          `json:"customer_id"`
	Name         string              `json:"name"`
	StartAt      string              `json:"start_at"`
	EndAt        string              `json:"end_at"`
	ContactName  string              `json:"contact_name"`
	ContactEmail string              `json:"contact_email"`
	ContactPhone string              `json:"contact_phone"`
	VenueAddress string              `json:"venue_address"`
	Budget       int64               `json:"budget"`
	Positions    []ShopQuotePosition `json:"positions"`
}

// ShopMail is a message that is due.
type ShopMail struct {
	Order ShopOrder
	Kind  string
}

// ShopNotice tells staff about something a customer did.
type ShopNotice struct {
	OrderID, TenantID uuid.UUID
	Number, Kind      string
	StartsAt, EndsAt  time.Time
	Positions         int
}

// ShopRepository stores settings and orders.
type ShopRepository interface {
	Settings(ctx context.Context, tenant uuid.UUID) (*ShopSettings, error)
	SaveSettings(ctx context.Context, actor uuid.UUID, settings *ShopSettings) error

	// Create stores the order once per operation and returns the stored one.
	Create(ctx context.Context, order *ShopOrder) (*ShopOrder, error)
	FindOperation(ctx context.Context, tenant, operation uuid.UUID) (*ShopOrder, error)
	// CustomerLanguage is the language for documents of a customer, empty without a choice.
	CustomerLanguage(ctx context.Context, tenant, id uuid.UUID) (string, error)
	ByToken(ctx context.Context, tenant uuid.UUID, token string) (*ShopOrder, error)
	Withdraw(ctx context.Context, tenant uuid.UUID, token string) (*ShopOrder, error)

	List(ctx context.Context, tenant uuid.UUID, filter ShopOrderFilter) ([]ShopOrder, int64, error)
	Get(ctx context.Context, tenant, id uuid.UUID) (*ShopOrder, error)
	SaveNote(ctx context.Context, tenant, id uuid.UUID, note string) error
	SameEmail(ctx context.Context, tenant uuid.UUID, email string) ([]*Customer, error)
	// Begin locks the order, settles the customer and marks a direct confirmation.
	Begin(ctx context.Context, acceptance ShopAcceptance) (*ShopOrder, error)
	KeepQuote(ctx context.Context, tenant, id uuid.UUID, quote *ShopQuoteDocument) (*ShopOrder, error)
	KeepProject(ctx context.Context, tenant, id, project uuid.UUID) error
	Confirm(ctx context.Context, tenant, id, actor uuid.UUID, message string) (*ShopOrder, error)
	Reject(ctx context.Context, tenant, id, actor uuid.UUID, message string) (*ShopOrder, error)

	// ClaimMails marks due messages as being sent, so none goes out twice.
	ClaimMails(ctx context.Context) ([]ShopMail, error)
	FinishMail(ctx context.Context, order uuid.UUID, kind string, sent, retry bool) error
	OpenNotices(ctx context.Context) ([]ShopNotice, error)
	NoticeSent(ctx context.Context, notice ShopNotice) error
	// Expire removes personal data from orders whose retention has ended.
	Expire(ctx context.Context) (int64, error)

	PersonOrders
}
