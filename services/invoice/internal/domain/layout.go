package domain

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Belegarten mit eigenen Texten und Angaben. Teil- und Abschlagsrechnungen sowie
// Gutschrift und Storno teilen sich je eine Vorlage.
const (
	LayoutQuote             = "quote"
	LayoutOrderConfirmation = "order_confirmation"
	LayoutInvoice           = "invoice"
	LayoutPartialInvoice    = "partial_invoice"
	LayoutCreditNote        = "credit_note"
	LayoutDunning           = "dunning"
	LayoutDeliveryNote      = "delivery_note"
	LayoutReturnNote        = "return_note"
	LayoutDeposit           = "deposit_receipt"
)

// LayoutTypes ist die Reihenfolge in der Oberfläche.
var LayoutTypes = []string{LayoutQuote, LayoutOrderConfirmation, LayoutInvoice, LayoutPartialInvoice, LayoutCreditNote, LayoutDunning, LayoutDeliveryNote, LayoutReturnNote, LayoutDeposit}

// LayoutForInvoice ordnet dem Rechnungstyp seine Vorlage zu.
func LayoutForInvoice(invoiceType string) string {
	switch invoiceType {
	case InvoiceTypePartial, InvoiceTypeAdvance:
		return LayoutPartialInvoice
	case InvoiceTypeCreditNote, InvoiceTypeReversal:
		return LayoutCreditNote
	default:
		return LayoutInvoice
	}
}

// Pflichtblöcke: Sie lassen sich verschieben, aber nie entfernen.
const (
	BlockCompany  = "company"
	BlockDocument = "document"
	BlockTax      = "tax"
	BlockRegister = "register"
	BlockBank     = "bank"
	BlockTaxNote  = "tax_note"
)

// Plätze auf dem Beleg. Mehrere Blöcke am selben Platz stehen untereinander.
const (
	SlotHeaderLeft   = "header_left"
	SlotHeaderCenter = "header_center"
	SlotHeaderRight  = "header_right"
	SlotInfo         = "info"
	SlotBelowTitle   = "below_title"
	SlotBelowTotals  = "below_totals"
	SlotFooter1      = "footer_1"
	SlotFooter2      = "footer_2"
	SlotFooter3      = "footer_3"
	SlotFooter4      = "footer_4"
)

// LayoutStyle ist das Aussehen. Es gilt gemeinsam oder je Belegart eigens.
type LayoutStyle struct {
	LogoPosition string            `json:"logo_position"` // left, center, right, none
	LogoWidth    int               `json:"logo_width"`    // Millimeter
	AccentColor  string            `json:"accent_color"`  // #RRGGBB
	Font         string            `json:"font"`
	FontSize     float64           `json:"font_size"` // Punkt
	Window       string            `json:"window"`    // DIN 5008 A oder B
	TableHeader  string            `json:"table_header"`
	RowLines     bool              `json:"row_lines"`
	RowStripes   bool              `json:"row_stripes"`
	Blocks       map[string]string `json:"blocks"` // Pflichtblock -> Platz
	Footer       []string          `json:"footer"` // eigener Text je Fußzeilenspalte
}

// LayoutColumn ist eine Spalte der Positionstabelle; die Breite ist ein Verhältnis.
type LayoutColumn struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Width   int    `json:"width"`
	Visible bool   `json:"visible"`
}

// LayoutText ist ein eigener Textblock.
type LayoutText struct {
	Enabled  bool   `json:"enabled"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Position string `json:"position"` // before_items, after_totals, before_footer, last_page
}

// LayoutContact wählt den Ansprechpartner: Ersteller des Belegs oder feste Person.
type LayoutContact struct {
	Mode  string `json:"mode"` // author, fixed
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
}

// LayoutContent sind Angaben und Texte einer Belegart.
type LayoutContent struct {
	Columns      []LayoutColumn  `json:"columns"`
	Options      map[string]bool `json:"options"`
	Intro        string          `json:"intro"`
	Closing      string          `json:"closing"`
	PaymentTerms string          `json:"payment_terms"`
	Texts        []LayoutText    `json:"texts"`
	Contact      LayoutContact   `json:"contact"`
}

// LayoutDocument ist die Vorlage einer Belegart. Ohne eigenes Aussehen gilt das gemeinsame.
type LayoutDocument struct {
	Style   *LayoutStyle  `json:"style"`
	Content LayoutContent `json:"content"`
}

// LayoutSettings sind alle Vorlagen einer Firma.
type LayoutSettings struct {
	Style     LayoutStyle               `json:"style"`
	Documents map[string]LayoutDocument `json:"documents"`
	// Translations sind eigene Texte je Sprache: deutscher Text -> Übersetzung.
	Translations map[string]map[string]string `json:"translations,omitempty"`
}

// LayoutRecord ist der gespeicherte Stand; ohne Eintrag gilt Revision 0.
type LayoutRecord struct {
	Revision  int64
	Settings  json.RawMessage
	UpdatedAt time.Time
}

// LayoutContext sind Angaben aus anderen Diensten zum Zeitpunkt des Belegs.
type LayoutContext struct {
	CustomerNumber  string   `json:"customer_number,omitempty"`
	ProjectName     string   `json:"project_name,omitempty"`
	ProjectNumber   string   `json:"project_number,omitempty"`
	RentalStart     string   `json:"rental_start,omitempty"`
	RentalEnd       string   `json:"rental_end,omitempty"`
	DeliveryAddress string   `json:"delivery_address,omitempty"`
	Author          *Contact `json:"author,omitempty"`
	// Gewicht und Volumen der Geräte; unvollständig, wenn Angaben fehlen.
	WeightGrams    int64 `json:"weight_grams,omitempty"`
	VolumeLitres   int64 `json:"volume_litres,omitempty"`
	WeightComplete bool  `json:"weight_complete,omitempty"`
	VolumeComplete bool  `json:"volume_complete,omitempty"`
}

// Contact ist eine Person mit Kontaktdaten.
type Contact struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
}

// LayoutSnapshot ist die für einen Beleg festgeschriebene Gestaltung. Renderer nennt
// die Fassung der Darstellung, damit alte Belege auch später gleich aussehen.
type LayoutSnapshot struct {
	Renderer int           `json:"renderer"`
	Revision int64         `json:"revision"`
	Type     string        `json:"type"`
	Style    LayoutStyle   `json:"style"`
	Content  LayoutContent `json:"content"`
	Context  LayoutContext `json:"context"`
	LogoID   string        `json:"logo_id,omitempty"`
	Logo     []byte        `json:"-"`
}

// LayoutRepository speichert Vorlagen und festgeschriebene Gestaltungen.
type LayoutRepository interface {
	// Get liefert nil, solange die Firma nichts gespeichert hat.
	Get(ctx context.Context, tenantID uuid.UUID) (*LayoutRecord, error)
	// Save schreibt nur, wenn revision noch dem gespeicherten Stand entspricht.
	Save(ctx context.Context, tenantID, userID uuid.UUID, revision int64, settings json.RawMessage) (*LayoutRecord, error)
	// Freeze legt die Gestaltung eines Belegs fest; für Rechnungen genau einmal.
	Freeze(ctx context.Context, tenantID, documentID uuid.UUID, kind string, snapshot *LayoutSnapshot) error
	// Frozen liefert nil für Belege ohne festgeschriebene Gestaltung.
	Frozen(ctx context.Context, tenantID, documentID uuid.UUID) (*LayoutSnapshot, error)
	// Unfreeze gibt ein Angebot wieder frei, das zurück in den Entwurf geht.
	Unfreeze(ctx context.Context, tenantID, documentID uuid.UUID) error
	SaveAuthor(ctx context.Context, tenantID, documentID uuid.UUID, author Contact) error
	Author(ctx context.Context, tenantID, documentID uuid.UUID) (*Contact, error)
	// SaveLetter bewahrt das versendete Mahnschreiben auf; Letter liefert sonst nil.
	SaveLetter(ctx context.Context, tenantID, dunningID uuid.UUID, pdf []byte) error
	Letter(ctx context.Context, tenantID, dunningID uuid.UUID) ([]byte, error)
}

// BusinessDocument ist ein fertiger Beleg ohne Rechnungscharakter: Auftragsbestätigung,
// Lieferschein oder Rückgabeschein. Das PDF wird unverändert aufbewahrt.
type BusinessDocument struct {
	ID           uuid.UUID  `json:"id"`
	TenantID     uuid.UUID  `json:"-"`
	Kind         string     `json:"kind"`
	Number       string     `json:"number"`
	DocumentDate string     `json:"document_date"`
	CustomerName string     `json:"customer_name"`
	QuoteID      *uuid.UUID `json:"quote_id,omitempty"`
	ProjectID    *uuid.UUID `json:"project_id,omitempty"`
	PacklistID   *uuid.UUID `json:"packlist_id,omitempty"`
	RequestID    uuid.UUID  `json:"-"`
	CreatedBy    uuid.UUID  `json:"-"`
	CreatedAt    time.Time  `json:"created_at"`
	// SentAt und SentTo nennen den letzten Versand per E-Mail.
	SentAt *time.Time `json:"sent_at,omitempty"`
	SentTo string     `json:"sent_to,omitempty"`
	PDF    []byte     `json:"-"`
}

// DocumentFilter grenzt die Liste auf Angebot oder Projekt ein.
type DocumentFilter struct {
	QuoteID   *uuid.UUID
	ProjectID *uuid.UUID
}

// DocumentRepository speichert Belege ohne Rechnungscharakter.
type DocumentRepository interface {
	Create(ctx context.Context, document *BusinessDocument) error
	Get(ctx context.Context, id, tenantID uuid.UUID) (*BusinessDocument, error)
	// ByRequest findet den Beleg zu einer wiederholten Anfrage oder liefert nil.
	ByRequest(ctx context.Context, tenantID, requestID uuid.UUID) (*BusinessDocument, error)
	List(ctx context.Context, tenantID uuid.UUID, filter DocumentFilter) ([]*BusinessDocument, error)
	// AddMail vermerkt den Versand und trägt ihn in den Beleg ein.
	AddMail(ctx context.Context, document *BusinessDocument, to string, userID uuid.UUID) error
}
