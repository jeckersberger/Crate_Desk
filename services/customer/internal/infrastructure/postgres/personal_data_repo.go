package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

// PersonalDataRepo implements domain.PersonalDataRepository.
type PersonalDataRepo struct{ pool *pgxpool.Pool }

func NewPersonalDataRepo(pool *pgxpool.Pool) *PersonalDataRepo { return &PersonalDataRepo{pool: pool} }

func (r *PersonalDataRepo) AnonymizeCustomer(ctx context.Context, id, tenantID uuid.UUID) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var done *time.Time
		var email string
		err := tx.QueryRow(ctx, `SELECT anonymized_at, COALESCE(email,'') FROM customers WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenantID).Scan(&done, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("personal_data_repo: lock: %w", err)
		}
		if done != nil {
			return personaldata.ErrAlreadyDone
		}
		if err := anonymizeShopOrders(ctx, tx, tenantID, id, email, true); err != nil {
			return err
		}
		// Kunden- und Debitorennummer bleiben: Buchhaltung und Rechnungen verweisen darauf.
		if _, err := tx.Exec(ctx, `UPDATE customers SET
				company_name=concat_ws(' ', 'Anonymisierter Kunde', NULLIF(customer_number,'')),
				email=NULL, phone=NULL, mobile=NULL, website=NULL, notes=NULL,
				billing_address_street=NULL, billing_address_city=NULL, billing_address_zip=NULL, billing_address_country=NULL,
				shipping_address_street=NULL, shipping_address_city=NULL, shipping_address_zip=NULL, shipping_address_country=NULL,
				tax_id=NULL, vat_id=NULL, vat_country=NULL, tax_number=NULL, leitweg_id=NULL, electronic_address=NULL, electronic_address_scheme=NULL,
				is_active=FALSE, anonymized_at=NOW()
			WHERE id=$1 AND tenant_id=$2`, id, tenantID); err != nil {
			return fmt.Errorf("personal_data_repo: customer: %w", err)
		}
		// Die Notizen zu den Personen hängen an den Kontakten und gehen mit.
		if _, err := tx.Exec(ctx, `DELETE FROM contacts WHERE customer_id=$1 AND tenant_id=$2`, id, tenantID); err != nil {
			return fmt.Errorf("personal_data_repo: contacts: %w", err)
		}
		return nil
	})
}

// anonymizeShopOrders entfernt die Person aus ihren Bestellungen im Webshop. Offene verhindern den Vorgang.
func anonymizeShopOrders(ctx context.Context, tx pgx.Tx, tenant, customer uuid.UUID, email string, wholeCustomer bool) error {
	var open bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM shop_orders o WHERE `+personOrders+` AND o.status IN ('open','quoted','confirming'))`,
		tenant, customer, email, wholeCustomer).Scan(&open); err != nil {
		return fmt.Errorf("personal_data_repo: shop orders: %w", err)
	}
	if open {
		return personaldata.ErrOpenItems
	}
	if _, err := tx.Exec(ctx, `UPDATE shop_orders o SET `+removePerson+` WHERE `+personOrders, tenant, customer, email, wholeCustomer); err != nil {
		return fmt.Errorf("personal_data_repo: shop orders: %w", err)
	}
	return nil
}
