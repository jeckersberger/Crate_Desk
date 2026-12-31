package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// How the shop takes orders. Either way the contract needs the confirmation of the company.
const (
	ShopRequest = "request"
	ShopOrdered = "order"
)

// ShopVatRate is the regular rate in basis points, as on new quotes.
const ShopVatRate = 1900

const (
	maxShopGreeting = 2000
	maxShopTerms    = 50000
)

// ShopSettings of one company. The zero row of a new company keeps the shop off.
type ShopSettings struct {
	TenantID      uuid.UUID `json:"-"`
	Enabled       bool      `json:"enabled"`
	Mode          string    `json:"mode"`
	ShowPrices    bool      `json:"show_prices"`
	Pickup        bool      `json:"pickup"`
	Delivery      bool      `json:"delivery"`
	Greeting      string    `json:"greeting"`
	Terms         string    `json:"terms"`
	LeadHours     int       `json:"lead_hours"`
	MaxDays       int       `json:"max_days"`
	RetentionDays int       `json:"retention_days"`
	// DeliveryPricing says what a delivery costs.
	DeliveryPricing ShopDeliveryPricing `json:"delivery_pricing"`
}

func DefaultShopSettings(tenant uuid.UUID) *ShopSettings {
	return &ShopSettings{TenantID: tenant, Mode: ShopRequest, ShowPrices: true, Pickup: true, LeadHours: 24, MaxDays: 90, RetentionDays: 180,
		DeliveryPricing: ShopDeliveryPricing{Mode: DeliveryOnRequest, Zones: []ShopZone{}}}
}

func (s *ShopSettings) Normalize() error {
	if err := tidy([]textField{{"Der Begrüßungstext", &s.Greeting, maxShopGreeting}, {"Die Mietbedingungen", &s.Terms, maxShopTerms}}); err != nil {
		return err
	}
	switch {
	case s.Mode != ShopRequest && s.Mode != ShopOrdered:
		return invalid("Bitte zwischen Anfrage und Bestellung wählen")
	case s.Mode == ShopOrdered && !s.ShowPrices:
		return invalid("Verbindliche Bestellungen brauchen sichtbare Preise. Bitte die Preise einblenden oder auf Anfragen umstellen")
	case !s.Pickup && !s.Delivery:
		return invalid("Bitte Abholung, Lieferung oder beides anbieten")
	case s.LeadHours < 0 || s.LeadHours > 8760:
		return invalid("Der Mindestvorlauf muss zwischen 0 und 8.760 Stunden liegen")
	case s.MaxDays < 1 || s.MaxDays > 366:
		return invalid("Die höchste Mietdauer muss zwischen 1 und 366 Tagen liegen")
	case s.RetentionDays < 1 || s.RetentionDays > 3650:
		return invalid("Die Aufbewahrung muss zwischen 1 und 3.650 Tagen liegen")
	}
	return s.DeliveryPricing.Normalize()
}

// TermsVersion names the exact wording a customer has seen.
func (s *ShopSettings) TermsVersion() string {
	if s.Terms == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(s.Terms))
	return hex.EncodeToString(sum[:8])
}

// ShopCompany is the company of this installation as the auth-service knows it.
type ShopCompany struct {
	TenantID         uuid.UUID `json:"tenant_id"`
	Name             string    `json:"name"`
	Street           string    `json:"street"`
	Zip              string    `json:"zip"`
	City             string    `json:"city"`
	Phone            string    `json:"phone"`
	Email            string    `json:"email"`
	Kleinunternehmer bool      `json:"kleinunternehmer"`
}

// MissingDetails lists what imprint and privacy notice still need.
func (c *ShopCompany) MissingDetails() []string {
	missing := []string{}
	for _, field := range []struct{ label, value string }{
		{"Firmenname", c.Name}, {"Straße", c.Street}, {"Postleitzahl", c.Zip}, {"Ort", c.City}, {"E-Mail-Adresse", c.Email},
	} {
		if field.value == "" {
			missing = append(missing, field.label)
		}
	}
	return missing
}

// VatRate is what the shop adds to net prices.
func (c *ShopCompany) VatRate() int64 {
	if c.Kleinunternehmer {
		return 0
	}
	return ShopVatRate
}

// ShopVat rounds half up like quotes and invoices do.
func ShopVat(net, rate int64) int64 { return (net*rate + 5000) / 10000 }

// ShopRef names one device, equipment type or set.
type ShopRef struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
}

// Kinds of a ShopRef.
const (
	ShopDevice = "device"
	ShopType   = "type"
	ShopSet    = "set"
)

func (r ShopRef) Valid() bool {
	return r.ID != uuid.Nil && (r.Kind == ShopDevice || r.Kind == ShopType || r.Kind == ShopSet)
}

type ShopLine struct {
	ShopRef
	Quantity int `json:"quantity"`
}

type ShopContent struct {
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Quantity int    `json:"quantity"`
}

// The following types repeat what the inventory-service answers.

type ShopItem struct {
	ShopRef
	Name        string      `json:"name"`
	Description string      `json:"description"`
	CategoryID  *uuid.UUID  `json:"category_id"`
	PhotoTypes  []uuid.UUID `json:"photo_type_ids"`
}

type ShopCategory struct {
	ID       uuid.UUID  `json:"id"`
	Name     string     `json:"name"`
	ParentID *uuid.UUID `json:"parent_id"`
}

type ShopSuggestion struct {
	ShopItem
	Quantity int `json:"quantity"`
}

type ShopDetail struct {
	ShopItem
	Included    []ShopContent    `json:"included"`
	Suggestions []ShopSuggestion `json:"suggestions"`
}

type ShopAllocation struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Name        string    `json:"name"`
	Unit        string    `json:"unit"`
	Quantity    int       `json:"quantity"`
	Included    bool      `json:"included"`
}

// ShopUsage sorts a line into the sections of the quote. DayRateNet is 0 when the price
// is no plain number of days.
type ShopUsage struct {
	Category   string `json:"category"`
	Consumable bool   `json:"consumable"`
	DayRateNet int64  `json:"day_rate_net"`
}

type ShopQuotedLine struct {
	ShopLine
	Found        bool   `json:"found"`
	Name         string `json:"name"`
	Unit         string `json:"unit"`
	Available    int    `json:"available"`
	Priced       bool   `json:"priced"`
	UnitPriceNet int64  `json:"unit_price_net"`
	ShopUsage
	Included    []ShopContent    `json:"included"`
	Allocations []ShopAllocation `json:"allocations"`
	Missing     []ShopContent    `json:"missing"`
}

type ShopQuote struct {
	Days  int              `json:"days"`
	Lines []ShopQuotedLine `json:"lines"`
}

type ShopQuery struct {
	Search, Kind string
	Category     *uuid.UUID
	Page         int
	PerPage      int
}

type ShopQuoteQuery struct {
	Start, End         string
	Lines              []ShopLine
	Separate, Accepted bool
}

type ShopPhoto struct {
	ReferenceType string    `json:"reference_type"`
	ReferenceID   uuid.UUID `json:"reference_id"`
	ID            uuid.UUID `json:"id"`
}

// ShopCatalog reaches the services that know offer, prices, pictures and company.
type ShopCatalog interface {
	Company(ctx context.Context) (*ShopCompany, error)
	Categories(ctx context.Context, tenant uuid.UUID) ([]ShopCategory, error)
	Items(ctx context.Context, tenant uuid.UUID, query ShopQuery) ([]ShopItem, int64, error)
	Detail(ctx context.Context, tenant uuid.UUID, ref ShopRef) (*ShopDetail, error)
	Quote(ctx context.Context, tenant uuid.UUID, query ShopQuoteQuery) (*ShopQuote, error)
	Photos(ctx context.Context, tenant uuid.UUID, equipment, types []uuid.UUID) ([]ShopPhoto, error)
	Image(ctx context.Context, tenant, id uuid.UUID, size string) ([]byte, error)
	// Distance is the drive one way in kilometres, through the route service of the company.
	Distance(ctx context.Context, tenant uuid.UUID, from, to string) (float64, error)
}

// ShopQuoteDocument is the part of a quote the shop has to know.
type ShopQuoteDocument struct {
	ID        uuid.UUID           `json:"id"`
	Number    string              `json:"quote_number"`
	Status    string              `json:"status"`
	ProjectID *uuid.UUID          `json:"project_id"`
	TotalNet  int64               `json:"total_net"`
	Items     []ShopQuotePosition `json:"items"`
}

// ShopShortage is material the project could not reserve.
type ShopShortage struct {
	Name    string `json:"name"`
	Missing int64  `json:"missing"`
	Message string `json:"message"`
}

// ShopBooking uses the existing ways to quote and project in the name of the person who accepts.
type ShopBooking interface {
	CreateQuote(ctx context.Context, authorization string, draft ShopQuoteDraft) (*ShopQuoteDocument, error)
	Quote(ctx context.Context, authorization string, id uuid.UUID) (*ShopQuoteDocument, error)
	SetQuoteStatus(ctx context.Context, authorization string, id uuid.UUID, status string) error
	CreateProject(ctx context.Context, authorization string, draft ShopProjectDraft) (uuid.UUID, []ShopShortage, error)
	LinkProject(ctx context.Context, authorization string, quote, project uuid.UUID) error
}

// ShopMailer sends one message to the address of an order.
type ShopMailer interface {
	// Send reports whether a failed message may be tried again.
	Send(ctx context.Context, tenant uuid.UUID, to, subject, html string) (retry bool, err error)
}

var (
	ErrShopChanged = errors.New("SHOP_CHANGED", "Die Angaben im Shop haben sich inzwischen geändert. Bitte die Seite neu laden und noch einmal prüfen.", http.StatusConflict)
	ErrShopPrice   = errors.New("SHOP_PRICE_CHANGED", "Der Preis hat sich geändert. Bitte prüfen Sie den neuen Gesamtpreis und senden Sie noch einmal ab.", http.StatusConflict)
	ErrShopStock   = errors.New("SHOP_NOT_AVAILABLE", "Nicht mehr alles ist im gewünschten Zeitraum verfügbar. Bitte passen Sie den Warenkorb an.", http.StatusConflict)
	ErrShopLimit   = errors.New("SHOP_LIMIT", "Es liegen schon mehrere offene Bestellungen vor. Bitte warten Sie auf unsere Antwort oder rufen Sie uns an.", http.StatusTooManyRequests)
	ErrShopState   = errors.New("SHOP_ORDER_STATE", "Der Stand der Bestellung hat sich inzwischen geändert. Bitte neu laden.", http.StatusConflict)
)
