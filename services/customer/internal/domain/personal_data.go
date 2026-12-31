package domain

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

// Disclosure sind alle in diesem Dienst gespeicherten Angaben zu einem Kunden oder,
// wenn Customer fehlt, zu einem einzelnen Ansprechpartner.
type Disclosure struct {
	Customer *Customer         `json:"customer,omitempty"`
	Contacts []DisclosedPerson `json:"contacts"`
	// ShopOrders sind die Bestellungen der Person im Webshop.
	ShopOrders []ShopOrder `json:"shop_orders"`
}

// DisclosedPerson ist ein Ansprechpartner mit allen Notizen.
type DisclosedPerson struct {
	*Contact
	NoteEntries []*ContactNote `json:"note_entries"`
}

// PersonalDataRepository entfernt Personendaten endgültig.
type PersonalDataRepository interface {
	// AnonymizeCustomer meldet personaldata.ErrAlreadyDone, wenn nichts mehr zu tun ist.
	AnonymizeCustomer(ctx context.Context, id, tenantID uuid.UUID) error
}

// PersonOrders kennt die Bestellungen einer Person im Webshop. Zu einem Kunden gehören
// mit whole alle seine Bestellungen, zu einem Ansprechpartner nur die mit seiner E-Mail.
type PersonOrders interface {
	PersonOrders(ctx context.Context, tenant, customer uuid.UUID, email string, whole bool) ([]ShopOrder, error)
	AnonymizePerson(ctx context.Context, tenant, customer uuid.UUID, email string) error
}

// OpenWork kennt die Vorgänge anderer Dienste. authorization ist der Anmeldenachweis der
// handelnden Person; Rechte und Firma prüft damit der jeweilige Dienst selbst.
type OpenWork interface {
	// Invoices nennt offene Rechnungen und Angebote sowie Entwürfe eines Kunden.
	Invoices(ctx context.Context, authorization string, customerID uuid.UUID) ([]personaldata.Item, error)
	// Preview und Anonymize betreffen Projekte und Aufgaben.
	Preview(ctx context.Context, authorization string, subject personaldata.Subject) (personaldata.Overview, error)
	Anonymize(ctx context.Context, authorization string, subject personaldata.Subject) error
}
