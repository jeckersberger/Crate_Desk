package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// CustomerDetails sind Angaben aus der Kundenkartei, die nicht im Beleg selbst stehen.
type CustomerDetails struct{ Name, Number, BillingAddress, DeliveryAddress, Language string }

// ProjectDetails sind die für Belege nötigen Angaben eines Projekts.
type ProjectDetails struct {
	Name, Number, Start, End, Venue string
	CustomerID                      *uuid.UUID
}

// Device ist ein Gerät eines Projekts oder einer Packliste mit seinen Bewegungen.
type Device struct {
	EquipmentID                              uuid.UUID
	Name, Serial, Note                       string
	Planned, Packed, Issued, Intact, Damaged int64
	Open                                     int64
}

// DetailProvider liest Angaben anderer Dienste. Nicht vorhandene Einträge ergeben nil,
// nicht erreichbare Dienste einen Fehler.
type DetailProvider interface {
	Logo(ctx context.Context, authorization string) ([]byte, error)
	Me(ctx context.Context, authorization string) (*domain.Contact, error)
	Customer(ctx context.Context, authorization string, id uuid.UUID) (*CustomerDetails, error)
	Project(ctx context.Context, authorization string, id uuid.UUID) (*ProjectDetails, error)
	// Loads liefert Gewicht und Volumen je Gerät; unbekannte Geräte fehlen.
	Loads(ctx context.Context, authorization string, ids []uuid.UUID) (map[uuid.UUID]Load, error)
	// Devices liefert die Geräte einer Packliste oder, ohne Packliste, des ganzen Projekts.
	Devices(ctx context.Context, authorization string, projectID uuid.UUID, packlistID *uuid.UUID) ([]Device, error)
}

// Load ist das Gewicht und Volumen eines Geräts, 0 ohne Angabe.
type Load struct{ Grams, CubicMM int64 }

// Designer stellt für jeden Beleg die passende Gestaltung zusammen.
type Designer struct {
	store   domain.Store
	details DetailProvider
	logger  zerolog.Logger
}

// NewDesigner erzeugt den Designer.
func NewDesigner(store domain.Store, details DetailProvider, logger zerolog.Logger) *Designer {
	return &Designer{store: store, details: details, logger: logger}
}

// designRequest nennt den Beleg, für den eine Gestaltung gesucht wird. final verlangt
// vollständige Angaben; bei Entwürfen fehlt lieber eine Angabe, als dass die Ansicht ausfällt.
type designRequest struct {
	kind                  string
	tenantID, documentID  uuid.UUID
	customerID, projectID *uuid.UUID
	quoteID               *uuid.UUID // Angebot, dessen Geräte zählen
	authorization         string
	language              string
	fallback              domain.Contact
	final                 bool
	current               bool // Ansprechpartner ist, wer den Beleg gerade erstellt
}

func issuerContact(issuer *domain.Issuer) domain.Contact {
	return domain.Contact{Name: issuer.ContactName, Phone: firstNonEmpty(issuer.ContactPhone, issuer.Phone), Email: firstNonEmpty(issuer.ContactEmail, issuer.Email)}
}

// loadSettings liest die gespeicherten Vorlagen oder die Standardvorlagen.
func loadSettings(ctx context.Context, layouts domain.LayoutRepository, tenantID uuid.UUID) (domain.LayoutSettings, int64, error) {
	record, err := layouts.Get(ctx, tenantID)
	if err != nil || record == nil {
		return defaultSettings(), 0, err
	}
	settings, err := readSettings(record.Settings)
	return settings, record.Revision, err
}

// resolve stellt die aktuelle Gestaltung zusammen.
func (d *Designer) resolve(ctx context.Context, request designRequest) (*domain.LayoutSnapshot, error) {
	settings, revision, err := loadSettings(ctx, d.store.Repos().Layouts, request.tenantID)
	if err != nil {
		return nil, err
	}
	return d.compose(ctx, settings, revision, request)
}

func (d *Designer) compose(ctx context.Context, settings domain.LayoutSettings, revision int64, request designRequest) (*domain.LayoutSnapshot, error) {
	words := wording{code: request.language, own: settings.Translations[request.language]}
	style, content := words.layout(resolveLayout(settings, request.kind))
	snapshot := &domain.LayoutSnapshot{Renderer: sheetRenderer, Revision: revision, Type: request.kind, Style: style, Content: content}
	optional := func(what string, err error) error {
		if err == nil {
			return nil
		}
		if request.final {
			return err
		}
		d.logger.Warn().Err(err).Str("detail", what).Msg("document detail unavailable, preview continues without it")
		return nil
	}
	if style.LogoPosition != "none" {
		logo, err := d.details.Logo(ctx, request.authorization)
		if err = optional("logo", err); err != nil {
			return nil, err
		}
		if len(logo) > 0 {
			snapshot.Logo = logo
			sum := sha256.Sum256(logo)
			snapshot.LogoID = hex.EncodeToString(sum[:])
		}
	}
	// Platzhalter können Angaben brauchen, auch wenn die passende Zeile ausgeschaltet ist.
	uses := usedPlaceholders(style, content)
	needsProject := content.Options[optProject] || content.Options[optRentalPeriod] || content.Options[optDeliveryAddress] || uses("projekt", "projektnummer", "mietbeginn", "mietende")
	if request.projectID != nil && needsProject {
		project, err := d.details.Project(ctx, request.authorization, *request.projectID)
		if err = optional("project", err); err != nil {
			return nil, err
		}
		if project != nil {
			known := &snapshot.Context
			known.ProjectName, known.ProjectNumber, known.RentalStart, known.RentalEnd, known.DeliveryAddress = project.Name, project.Number, project.Start, project.End, project.Venue
		}
	}
	needsCustomer := content.Options[optCustomerNumber] || uses("kundennummer") || content.Options[optDeliveryAddress] && snapshot.Context.DeliveryAddress == ""
	if request.customerID != nil && needsCustomer {
		customer, err := d.details.Customer(ctx, request.authorization, *request.customerID)
		if err = optional("customer", err); err != nil {
			return nil, err
		}
		if customer != nil {
			snapshot.Context.CustomerNumber = customer.Number
			snapshot.Context.DeliveryAddress = firstNonEmpty(snapshot.Context.DeliveryAddress, customer.DeliveryAddress)
		}
	}
	if request.quoteID != nil && content.Options[optWeight] && content.Options[optCover] {
		if err := d.weigh(ctx, request, &snapshot.Context); err != nil { // nur eine Zugabe, nie ein Grund zum Abbruch
			d.logger.Warn().Err(err).Msg("document weight unavailable, continuing without it")
		}
	}
	if content.Contact.Mode == "author" {
		author, err := d.store.Repos().Layouts.Author(ctx, request.tenantID, request.documentID)
		if err != nil {
			return nil, err
		}
		if author == nil && request.current {
			if me, err := d.details.Me(ctx, request.authorization); err == nil && me != nil && me.Name != "" {
				author = me
			}
		}
		if author == nil {
			author = &request.fallback
		}
		if author.Name != "" {
			snapshot.Context.Author = author
		}
	}
	return snapshot, nil
}

// weigh summiert Gewicht und Volumen der angebotenen Geräte.
func (d *Designer) weigh(ctx context.Context, request designRequest, known *domain.LayoutContext) error {
	items, err := d.store.Repos().QuoteItems.ListByQuote(ctx, *request.quoteID, request.tenantID)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for _, item := range items {
		if item.EquipmentID != nil && !slices.Contains(ids, *item.EquipmentID) {
			ids = append(ids, *item.EquipmentID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	loads, err := d.details.Loads(ctx, request.authorization, ids)
	if err != nil {
		return err
	}
	known.WeightComplete, known.VolumeComplete = true, true
	volume := int64(0)
	for _, item := range items {
		load := Load{}
		if item.EquipmentID != nil {
			load = loads[*item.EquipmentID]
		} else if item.Section != domain.SectionRental {
			continue
		}
		known.WeightGrams += load.Grams * item.Quantity.Thousandths() / 1000
		volume += load.CubicMM / 1000 * item.Quantity.Thousandths() / 1000
		known.WeightComplete, known.VolumeComplete = known.WeightComplete && load.Grams > 0, known.VolumeComplete && load.CubicMM > 0
	}
	known.VolumeLitres = volume / 1000
	return nil
}

// usedPlaceholders meldet, ob einer der genannten Platzhalter vorkommt.
func usedPlaceholders(style domain.LayoutStyle, content domain.LayoutContent) func(...string) bool {
	texts := append([]string{content.Intro, content.Closing, content.PaymentTerms, content.Contact.Name}, style.Footer...)
	for _, text := range content.Texts {
		texts = append(texts, text.Title, text.Text)
	}
	for _, entry := range content.Columns {
		texts = append(texts, entry.Label)
	}
	all := strings.Join(texts, "\n")
	return func(keys ...string) bool {
		for _, key := range keys {
			if strings.Contains(all, "{{"+key+"}}") {
				return true
			}
		}
		return false
	}
}

// RememberAuthor merkt sich, wer einen Beleg angelegt hat. Ein Fehler darf das Anlegen
// nicht verhindern; dann steht später der Ansprechpartner der Firma auf dem Beleg.
func (d *Designer) RememberAuthor(ctx context.Context, tenantID, documentID uuid.UUID, authorization string) {
	author, err := d.details.Me(ctx, authorization)
	if err == nil && author != nil && author.Name != "" {
		err = d.store.Repos().Layouts.SaveAuthor(ctx, tenantID, documentID, *author)
	}
	if err != nil {
		d.logger.Warn().Err(err).Str("document_id", documentID.String()).Msg("document author not recorded")
	}
}

func invoiceDesign(inv *domain.Invoice, issuer *domain.Issuer, authorization string, final bool) designRequest {
	return designRequest{kind: domain.LayoutForInvoice(inv.InvoiceType), tenantID: inv.TenantID, documentID: inv.ID, customerID: inv.CustomerID, projectID: inv.ProjectID,
		language: inv.Language, authorization: authorization, fallback: issuerContact(issuer), final: final}
}

func quoteDesign(q *domain.Quote, kind string, issuer *domain.Issuer, authorization string, final bool) designRequest {
	return designRequest{kind: kind, tenantID: q.TenantID, documentID: q.ID, customerID: q.CustomerID, projectID: q.ProjectID, quoteID: &q.ID,
		language: q.Language, authorization: authorization, fallback: issuerContact(issuer), final: final}
}

// ---------------------------------------------------------------------------
// Vorlagen lesen, speichern und vorführen
// ---------------------------------------------------------------------------

// LayoutView ist die Antwort für den Editor.
type LayoutView struct {
	Revision  int64                 `json:"revision"`
	UpdatedAt *time.Time            `json:"updated_at"`
	Settings  domain.LayoutSettings `json:"settings"`
	Defaults  domain.LayoutSettings `json:"defaults"`
	Rules     LayoutRules           `json:"rules"`
}

// LayoutService verwaltet die Vorlagen einer Firma.
type LayoutService struct {
	store    domain.Store
	company  CompanyProvider
	designer *Designer
}

// NewLayoutService erzeugt den Dienst.
func NewLayoutService(store domain.Store, company CompanyProvider, designer *Designer) *LayoutService {
	return &LayoutService{store: store, company: company, designer: designer}
}

// Get liefert Vorlagen, Standardvorlagen und alle erlaubten Werte.
func (s *LayoutService) Get(ctx context.Context, tenantID uuid.UUID) (*LayoutView, error) {
	view := &LayoutView{Settings: defaultSettings(), Defaults: defaultSettings(), Rules: layoutRules()}
	record, err := s.store.Repos().Layouts.Get(ctx, tenantID)
	if err != nil || record == nil {
		return view, err
	}
	view.Revision, view.UpdatedAt = record.Revision, &record.UpdatedAt
	view.Settings, err = readSettings(record.Settings)
	return view, err
}

// SaveLayoutRequest speichert alle Vorlagen auf einmal. Revision ist der Stand, der
// bearbeitet wurde.
type SaveLayoutRequest struct {
	Revision *int64                 `json:"revision"`
	Settings *domain.LayoutSettings `json:"settings"`
}

// Save prüft und speichert; hat jemand anderes inzwischen gespeichert, gibt es einen Konflikt.
func (s *LayoutService) Save(ctx context.Context, tenantID, userID uuid.UUID, req SaveLayoutRequest) (*LayoutView, error) {
	if req.Revision == nil || *req.Revision < 0 || req.Settings == nil {
		return nil, badRequest("Die Anfrage ist unvollständig.")
	}
	if err := validateSettings(req.Settings); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(req.Settings)
	if err != nil {
		return nil, fmt.Errorf("encode layout settings: %w", err)
	}
	if _, err := s.store.Repos().Layouts.Save(ctx, tenantID, userID, *req.Revision, raw); err != nil {
		if isConflict(err) {
			return nil, conflict("Die Gestaltung wurde inzwischen von jemand anderem geändert. Bitte neu laden und die Änderungen erneut vornehmen.")
		}
		return nil, err
	}
	return s.Get(ctx, tenantID)
}

// PreviewRequest zeigt noch nicht gespeicherte Einstellungen an einem Beispielbeleg.
type PreviewRequest struct {
	Document string                 `json:"document"`
	Language string                 `json:"language"`
	Settings *domain.LayoutSettings `json:"settings"`
}

// Preview erzeugt das echte PDF mit Beispieldaten und den eigenen Firmendaten.
func (s *LayoutService) Preview(ctx context.Context, tenantID uuid.UUID, req PreviewRequest, authorization string) ([]byte, error) {
	if req.Settings == nil || layoutLabels[req.Document] == "" {
		return nil, badRequest("Die Belegart ist unbekannt.")
	}
	if err := documentLanguage(&req.Language); err != nil {
		return nil, err
	}
	if err := validateSettings(req.Settings); err != nil {
		return nil, err
	}
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.designer.compose(ctx, *req.Settings, 0, designRequest{kind: req.Document, tenantID: tenantID, language: req.Language, authorization: authorization, fallback: issuerContact(issuer)})
	if err != nil {
		return nil, err
	}
	author := snapshot.Context.Author
	if me, err := s.designer.details.Me(ctx, authorization); err == nil && me != nil && me.Name != "" {
		author = me
	}
	snapshot.Context = sampleContext(author)
	return renderSheet(sampleSheet(req.Document, req.Language, *issuer), *issuer, snapshot)
}
