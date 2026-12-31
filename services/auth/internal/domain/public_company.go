package domain

import (
	"context"

	"github.com/google/uuid"
)

// PublicCompany is what everybody may read before signing in: the details a
// company has to publish in its imprint and privacy notice, and the identifier
// for the sign-in form.
type PublicCompany struct {
	Name             string `json:"name"`
	Slug             string `json:"slug"`
	Street           string `json:"street"`
	Zip              string `json:"zip"`
	City             string `json:"city"`
	Country          string `json:"country"`
	Phone            string `json:"phone"`
	Email            string `json:"email"`
	VatID            string `json:"vat_id"`
	TradeRegister    string `json:"trade_register"`
	ManagingDirector string `json:"managing_director"`
	Hosting          string `json:"hosting"`
	ImprintExtra     string `json:"imprint_extra"`
	PrivacyExtra     string `json:"privacy_extra"`
}

// ShopCompany is what the web shop of an installation needs besides: which
// company it belongs to and whether it charges VAT (§ 19 UStG).
type ShopCompany struct {
	PublicCompany
	TenantID         uuid.UUID `json:"tenant_id"`
	Kleinunternehmer bool      `json:"kleinunternehmer"`
}

// PublicCompanyRepository reads the company of an installation.
type PublicCompanyRepository interface {
	// PublicCompany returns ErrNotFound unless exactly one company is active.
	PublicCompany(ctx context.Context) (*PublicCompany, error)
	// ShopCompany is the same company for the other services.
	ShopCompany(ctx context.Context) (*ShopCompany, error)
}
