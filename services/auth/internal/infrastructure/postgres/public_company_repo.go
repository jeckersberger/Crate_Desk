package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// PublicCompany reads the details of the only active company. With several
// companies none is named, so an installation never reveals its customers.
func (r *TenantRepo) PublicCompany(ctx context.Context) (*domain.PublicCompany, error) {
	company, err := r.ShopCompany(ctx)
	if err != nil {
		return nil, err
	}
	return &company.PublicCompany, nil
}

// ShopCompany reads the same company with what only other services may know.
func (r *TenantRepo) ShopCompany(ctx context.Context) (*domain.ShopCompany, error) {
	const query = `
		SELECT t.name, t.slug, COALESCE(t.address_street, ''), COALESCE(t.address_zip, ''), COALESCE(t.address_city, ''),
			COALESCE(t.address_country, ''), COALESCE(t.phone, ''), COALESCE(t.email, ''),
			COALESCE(NULLIF(d.value->>'vat_id', ''), t.vat_id, ''),
			COALESCE(d.value->>'trade_register', ''), COALESCE(d.value->>'managing_director', ''),
			COALESCE(l.value->>'hosting', ''), COALESCE(l.value->>'imprint_extra', ''), COALESCE(l.value->>'privacy_extra', ''),
			t.id, COALESCE(s.value->'enabled' = 'true'::jsonb, false)
		FROM tenants t
		LEFT JOIN tenant_config d ON d.tenant_id = t.id AND d.key = 'company.details'
		LEFT JOIN tenant_config l ON l.tenant_id = t.id AND l.key = 'company.legal'
		LEFT JOIN tenant_config s ON s.tenant_id = t.id AND s.key = 'finance.kleinunternehmer'
		WHERE t.is_active AND (SELECT count(*) FROM tenants WHERE is_active) = 1`

	c := &domain.ShopCompany{}
	err := r.pool.QueryRow(ctx, query).Scan(&c.Name, &c.Slug, &c.Street, &c.Zip, &c.City, &c.Country, &c.Phone, &c.Email,
		&c.VatID, &c.TradeRegister, &c.ManagingDirector, &c.Hosting, &c.ImprintExtra, &c.PrivacyExtra, &c.TenantID, &c.Kleinunternehmer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("tenant_repo: public_company: %w", err)
	}
	return c, nil
}
