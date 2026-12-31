// Package clients enthält die Aufrufe zu anderen Diensten von CrateDesk.
package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const maxResponse = 1 << 20

// Company liest die Firmendaten aus dem Auth-Dienst. Name und Anschrift stehen
// beim Mandanten, Steuer- und Bankdaten in den Einstellungen.
type Company struct {
	baseURL string
	client  *http.Client
}

// NewCompany erzeugt den Zugriff auf die Firmendaten.
func NewCompany(baseURL string) *Company {
	return &Company{baseURL: baseURL, client: &http.Client{Timeout: 5 * time.Second}}
}

type tenantData struct {
	Name, Email, Phone, Street, Zip, City, Country string
	TaxNumber, VatID, IBAN, BIC, BankName          string
}

func (t *tenantData) UnmarshalJSON(raw []byte) error {
	var wire struct {
		Name      string `json:"name"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
		Street    string `json:"address_street"`
		Zip       string `json:"address_zip"`
		City      string `json:"address_city"`
		Country   string `json:"address_country"`
		TaxNumber string `json:"tax_number"`
		VatID     string `json:"vat_id"`
		IBAN      string `json:"iban"`
		BIC       string `json:"bic"`
		BankName  string `json:"bank_name"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	*t = tenantData(wire)
	return nil
}

// Current liefert die Firmendaten der Firma, zu der das Token gehört. Ist der
// Dienst nicht erreichbar, gibt es einen Fehler statt erfundener Angaben.
func (c *Company) Current(ctx context.Context, authorization string) (*domain.Issuer, error) {
	var tenant tenantData
	if err := c.get(ctx, authorization, "/api/v1/tenants/current", &tenant); err != nil {
		return nil, err
	}
	var details struct {
		Value struct {
			TaxNumber        string `json:"tax_number"`
			VatID            string `json:"vat_id"`
			TradeRegister    string `json:"trade_register"`
			ManagingDirector string `json:"managing_director"`
			ContactName      string `json:"contact_name"`
			ContactPhone     string `json:"contact_phone"`
			ContactEmail     string `json:"contact_email"`
			Address          string `json:"electronic_address"`
			AddressScheme    string `json:"electronic_address_scheme"`
		} `json:"value"`
	}
	if err := c.get(ctx, authorization, "/api/v1/config/"+url.PathEscape("company.details"), &details); err != nil {
		return nil, err
	}
	var bank struct {
		Value struct {
			AccountHolder string `json:"account_holder"`
			IBAN          string `json:"iban"`
			BIC           string `json:"bic"`
			BankName      string `json:"bank_name"`
		} `json:"value"`
	}
	if err := c.get(ctx, authorization, "/api/v1/config/"+url.PathEscape("finance.bank_details"), &bank); err != nil {
		return nil, err
	}
	var terms struct {
		Value struct {
			Text string `json:"text"`
		} `json:"value"`
	}
	if err := c.get(ctx, authorization, "/api/v1/config/terms-conditions", &terms); err != nil {
		return nil, err
	}
	var small struct {
		Value struct {
			Enabled bool `json:"enabled"`
		} `json:"value"`
	}
	if err := c.get(ctx, authorization, "/api/v1/config/finance.kleinunternehmer", &small); err != nil {
		return nil, err
	}
	return &domain.Issuer{
		SmallBusiness: small.Value.Enabled,
		Terms:         terms.Value.Text,
		Name:          tenant.Name, Street: tenant.Street, Zip: tenant.Zip, City: tenant.City, Country: tenant.Country,
		Phone: tenant.Phone, Email: tenant.Email,
		TaxNumber: first(details.Value.TaxNumber, tenant.TaxNumber), VatID: first(details.Value.VatID, tenant.VatID),
		TradeRegister: details.Value.TradeRegister, ManagingDirector: details.Value.ManagingDirector,
		ContactName: details.Value.ContactName, ContactPhone: details.Value.ContactPhone, ContactEmail: details.Value.ContactEmail,
		ElectronicAddress: details.Value.Address, ElectronicAddressScheme: details.Value.AddressScheme,
		AccountHolder: bank.Value.AccountHolder, IBAN: first(bank.Value.IBAN, tenant.IBAN),
		BIC: first(bank.Value.BIC, tenant.BIC), BankName: first(bank.Value.BankName, tenant.BankName),
	}, nil
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

var errCompanyUnavailable = apperrors.New("COMPANY_UNAVAILABLE", "Die Firmendaten konnten nicht geladen werden. Bitte später erneut versuchen.", http.StatusServiceUnavailable)

func (c *Company) get(ctx context.Context, authorization, path string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("create company request: %w", err)
	}
	req.Header.Set("Authorization", authorization)
	resp, err := c.client.Do(req)
	if err != nil {
		return errCompanyUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errCompanyUnavailable
	}
	envelope := struct {
		Data any `json:"data"`
	}{Data: target}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&envelope); err != nil {
		return errCompanyUnavailable
	}
	return nil
}
