package application

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// PersonalDataService gibt Auskunft über Personendaten und entfernt sie.
type PersonalDataService struct {
	customers domain.CustomerRepository
	contacts  domain.ContactRepository
	notes     domain.ContactNoteRepository
	store     domain.PersonalDataRepository
	work      domain.OpenWork
	orders    domain.PersonOrders
	logger    zerolog.Logger
}

// WithShop nimmt die Bestellungen im Webshop dazu.
func (s *PersonalDataService) WithShop(orders domain.PersonOrders) *PersonalDataService {
	s.orders = orders
	return s
}

func (s *PersonalDataService) shopOrders(ctx context.Context, tenant, customer uuid.UUID, email string, whole bool) ([]domain.ShopOrder, error) {
	if s.orders == nil || !whole && email == "" {
		return []domain.ShopOrder{}, nil
	}
	return s.orders.PersonOrders(ctx, tenant, customer, email, whole)
}

// addShopOrders nennt offene Bestellungen und was aus den übrigen entfernt wird.
func addShopOrders(overview *personaldata.Overview, orders []domain.ShopOrder) {
	for _, order := range orders {
		if order.Pending() {
			overview.Open = append(overview.Open, personaldata.Item{Kind: "shop_order", ID: order.ID, Label: "Bestellung " + order.Number + " im Webshop", Reason: "Noch nicht bestätigt oder abgelehnt"})
		}
	}
	if len(orders) > 0 {
		overview.Removes = append(overview.Removes, "Name, Anschrift, Kontakt und Texte in Bestellungen aus dem Webshop: "+strconv.Itoa(len(orders)))
	}
}

func NewPersonalDataService(customers domain.CustomerRepository, contacts domain.ContactRepository, notes domain.ContactNoteRepository,
	store domain.PersonalDataRepository, work domain.OpenWork, logger zerolog.Logger) *PersonalDataService {
	return &PersonalDataService{customers: customers, contacts: contacts, notes: notes, store: store, work: work,
		logger: logger.With().Str("service", "personal_data").Logger()}
}

// Request nennt den Datensatz und den Anmeldenachweis der handelnden Person.
type Request struct {
	TenantID, ID  uuid.UUID
	Authorization string
}

var keptEverywhere = []string{
	"Festgeschriebene Rechnungen, Zahlungen und Mahnungen: Sie bleiben wegen der gesetzlichen Aufbewahrungspflicht unverändert, auch mit Name und Anschrift",
	"Angebote, Lieferscheine und andere Belege",
	"Dokumente, Bilder, Transportaufträge, Unterschriften und bereits verschickte Nachrichten",
	"Datensicherungen, bis sie überschrieben werden",
}

func (s *PersonalDataService) DiscloseCustomer(ctx context.Context, req Request) (*domain.Disclosure, error) {
	customer, err := s.customers.GetByID(ctx, req.ID, req.TenantID)
	if err != nil {
		return nil, err
	}
	contacts, err := s.contacts.ListByCustomer(ctx, req.ID, req.TenantID)
	if err != nil {
		return nil, err
	}
	orders, err := s.shopOrders(ctx, req.TenantID, customer.ID, customer.Email, true)
	if err != nil {
		return nil, err
	}
	return s.disclose(ctx, req, customer, contacts, orders)
}

func (s *PersonalDataService) DiscloseContact(ctx context.Context, req Request) (*domain.Disclosure, error) {
	contact, err := s.contacts.GetByID(ctx, req.ID, req.TenantID)
	if err != nil {
		return nil, err
	}
	orders, err := s.shopOrders(ctx, req.TenantID, contact.CustomerID, contact.Email, false)
	if err != nil {
		return nil, err
	}
	return s.disclose(ctx, req, nil, []*domain.Contact{contact}, orders)
}

func (s *PersonalDataService) disclose(ctx context.Context, req Request, customer *domain.Customer, contacts []*domain.Contact, orders []domain.ShopOrder) (*domain.Disclosure, error) {
	result := &domain.Disclosure{Customer: customer, Contacts: []domain.DisclosedPerson{}, ShopOrders: orders}
	for _, contact := range contacts {
		notes, err := s.notes.ListByContact(ctx, contact.ID, req.TenantID)
		if err != nil {
			return nil, err
		}
		if notes == nil {
			notes = []*domain.ContactNote{}
		}
		result.Contacts = append(result.Contacts, domain.DisclosedPerson{Contact: contact, NoteEntries: notes})
	}
	return result, nil
}

// customerOverview prüft alle Dienste. Antwortet einer nicht, gibt es keine Vorschau.
func (s *PersonalDataService) customerOverview(ctx context.Context, req Request) (*domain.Customer, *personaldata.Overview, error) {
	customer, err := s.customers.GetByID(ctx, req.ID, req.TenantID)
	if err != nil {
		return nil, nil, err
	}
	if customer.AnonymizedAt != nil {
		return nil, nil, personaldata.ErrAlreadyDone
	}
	open, err := s.work.Invoices(ctx, req.Authorization, req.ID)
	if err != nil {
		return nil, nil, err
	}
	projects, err := s.work.Preview(ctx, req.Authorization, personaldata.Subject{CustomerID: &req.ID})
	if err != nil {
		return nil, nil, err
	}
	overview := &personaldata.Overview{
		Open:    open,
		Removes: []string{"Name, Anschriften, E-Mail, Telefon, Internetseite, Steuerangaben und Notizen des Kunden", "Alle Ansprechpartner mit ihren Notizen"},
		Keeps:   []string{"Kundennummer und Debitorennummer für die Buchhaltung"},
	}
	overview.Add(projects)
	orders, err := s.shopOrders(ctx, req.TenantID, customer.ID, customer.Email, true)
	if err != nil {
		return nil, nil, err
	}
	addShopOrders(overview, orders)
	overview.Keeps = append(overview.Keeps, keptEverywhere...)
	return customer, overview.Normalize(), nil
}

func (s *PersonalDataService) PreviewCustomer(ctx context.Context, req Request) (*personaldata.Overview, error) {
	_, overview, err := s.customerOverview(ctx, req)
	return overview, err
}

// AnonymizeCustomer entfernt zuerst die Angaben in Projekten. Bricht der Vorgang danach
// ab, ist der Kunde noch vorhanden und derselbe Aufruf führt ihn zu Ende.
func (s *PersonalDataService) AnonymizeCustomer(ctx context.Context, req Request, confirm string) error {
	customer, overview, err := s.customerOverview(ctx, req)
	if err != nil {
		return err
	}
	if !personaldata.SameName(confirm, customer.CompanyName) {
		return personaldata.ErrNameMismatch
	}
	if len(overview.Open) > 0 {
		return personaldata.ErrOpenItems
	}
	if err := s.work.Anonymize(ctx, req.Authorization, personaldata.Subject{CustomerID: &req.ID}); err != nil {
		return err
	}
	if err := s.store.AnonymizeCustomer(ctx, req.ID, req.TenantID); err != nil {
		return err
	}
	s.logger.Info().Str("customer_id", req.ID.String()).Msg("customer anonymized")
	return nil
}

func contactName(c *domain.Contact) string { return strings.TrimSpace(c.FirstName + " " + c.LastName) }

func (s *PersonalDataService) contactOverview(ctx context.Context, req Request) (*domain.Contact, personaldata.Subject, *personaldata.Overview, error) {
	contact, err := s.contacts.GetByID(ctx, req.ID, req.TenantID)
	if err != nil {
		return nil, personaldata.Subject{}, nil, err
	}
	subject := personaldata.Subject{CustomerID: &contact.CustomerID, Contact: &personaldata.Contact{Name: contactName(contact), Email: contact.Email}}
	projects, err := s.work.Preview(ctx, req.Authorization, subject)
	if err != nil {
		return nil, subject, nil, err
	}
	notes, err := s.notes.ListByContact(ctx, contact.ID, req.TenantID)
	if err != nil {
		return nil, subject, nil, err
	}
	customer, err := s.customers.GetByID(ctx, contact.CustomerID, req.TenantID)
	if err != nil {
		return nil, subject, nil, err
	}
	overview := &personaldata.Overview{Removes: []string{"Der Ansprechpartner mit Name, E-Mail, Telefon, Funktion und Notizen"}}
	if len(notes) > 0 {
		overview.Removes = append(overview.Removes, "Gesprächsnotizen zu dieser Person: "+strconv.Itoa(len(notes)))
	}
	overview.Add(projects)
	// Steht dieselbe Adresse beim Kunden, gehören die Bestellungen zu ihm.
	if shared := strings.EqualFold(contact.Email, customer.Email); !shared {
		orders, err := s.shopOrders(ctx, req.TenantID, contact.CustomerID, contact.Email, false)
		if err != nil {
			return nil, subject, nil, err
		}
		addShopOrders(overview, orders)
	} else if contact.Email != "" {
		overview.Keeps = append(overview.Keeps, "Dieselbe E-Mail-Adresse steht auch beim Kunden selbst und bleibt dort, bis Sie sie ändern")
	}
	overview.Keeps = append(append(overview.Keeps, "Der Kunde mit seinen übrigen Ansprechpartnern"), keptEverywhere...)
	return contact, subject, overview.Normalize(), nil
}

func (s *PersonalDataService) PreviewContact(ctx context.Context, req Request) (*personaldata.Overview, error) {
	_, _, overview, err := s.contactOverview(ctx, req)
	return overview, err
}

func (s *PersonalDataService) AnonymizeContact(ctx context.Context, req Request, confirm string) error {
	contact, subject, overview, err := s.contactOverview(ctx, req)
	if err != nil {
		return err
	}
	if !personaldata.SameName(confirm, contactName(contact)) {
		return personaldata.ErrNameMismatch
	}
	if len(overview.Open) > 0 {
		return personaldata.ErrOpenItems
	}
	if err := s.work.Anonymize(ctx, req.Authorization, subject); err != nil {
		return err
	}
	customer, err := s.customers.GetByID(ctx, contact.CustomerID, req.TenantID)
	if err != nil {
		return err
	}
	if s.orders != nil && contact.Email != "" && !strings.EqualFold(contact.Email, customer.Email) {
		if err := s.orders.AnonymizePerson(ctx, req.TenantID, contact.CustomerID, contact.Email); err != nil {
			return err
		}
	}
	if err := s.contacts.Delete(ctx, req.ID, req.TenantID); err != nil {
		return err
	}
	s.logger.Info().Str("contact_id", req.ID.String()).Msg("contact anonymized")
	return nil
}
