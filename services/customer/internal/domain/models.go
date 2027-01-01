package domain

import (
	"time"

	"github.com/google/uuid"
)

// Customer represents a rental customer (company or individual).
type Customer struct {
	ID                     uuid.UUID `json:"id"`
	TenantID               uuid.UUID `json:"tenant_id"`
	CompanyName            string    `json:"company_name"`
	CustomerNumber         string    `json:"customer_number"`
	Email                  string    `json:"email"`
	Phone                  string    `json:"phone"`
	Mobile                 string    `json:"mobile"`
	Website                string    `json:"website"`
	BillingAddressStreet   string    `json:"billing_address_street"`
	BillingAddressCity     string    `json:"billing_address_city"`
	BillingAddressZip      string    `json:"billing_address_zip"`
	BillingAddressCountry  string    `json:"billing_address_country"`
	ShippingAddressStreet  string    `json:"shipping_address_street"`
	ShippingAddressCity    string    `json:"shipping_address_city"`
	ShippingAddressZip     string    `json:"shipping_address_zip"`
	ShippingAddressCountry string    `json:"shipping_address_country"`
	// TaxID is kept for older clients and always repeats VatID or TaxNumber.
	TaxID                   string    `json:"tax_id"`
	VatID                   string    `json:"vat_id"`
	TaxNumber               string    `json:"tax_number"`
	LeitwegID               string    `json:"leitweg_id"`
	ElectronicAddress       string    `json:"electronic_address"`
	ElectronicAddressScheme string    `json:"electronic_address_scheme"`
	Notes                   string    `json:"notes"`
	DiscountBP              int64     `json:"discount_bp"`       // suggested on new documents, 1000 = 10 %
	DocumentLanguage        string    `json:"document_language"` // language of new documents, empty = German
	IsActive                bool      `json:"is_active"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
	// AnonymizedAt is set once the personal data is gone; the record can no longer change.
	AnonymizedAt *time.Time `json:"anonymized_at,omitempty"`
}

// Contact represents a contact person associated with a customer.
type Contact struct {
	ID         uuid.UUID `json:"id"`
	TenantID   uuid.UUID `json:"tenant_id"`
	CustomerID uuid.UUID `json:"customer_id"`
	FirstName  string    `json:"first_name"`
	LastName   string    `json:"last_name"`
	Email      string    `json:"email"`
	Phone      string    `json:"phone"`
	Mobile     string    `json:"mobile"`
	Position   string    `json:"position"`
	IsPrimary  bool      `json:"is_primary"`
	Notes      string    `json:"notes"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ContactNote represents a note attached to a contact.
type ContactNote struct {
	ID        uuid.UUID  `json:"id"`
	TenantID  uuid.UUID  `json:"tenant_id"`
	ContactID uuid.UUID  `json:"contact_id"`
	Content   string     `json:"content"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// CustomerFilter holds filter/pagination parameters for listing customers.
type CustomerFilter struct {
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	// Archived selects archived customers instead of the active ones.
	Archived bool   `json:"archived,omitempty"`
	Search   string `json:"search,omitempty"`
	// IDs selects exactly these customers, archived ones included.
	IDs []uuid.UUID `json:"ids,omitempty"`
}
