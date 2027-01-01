package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// customerColumns lists all columns of the customers table for consistent scanning.
const customerColumns = `
	id, tenant_id, company_name, COALESCE(customer_number,''), COALESCE(email,''), COALESCE(phone,''), COALESCE(mobile,''), COALESCE(website,''),
	COALESCE(billing_address_street,''), COALESCE(billing_address_city,''), COALESCE(billing_address_zip,''), COALESCE(billing_address_country,''),
	COALESCE(shipping_address_street,''), COALESCE(shipping_address_city,''), COALESCE(shipping_address_zip,''), COALESCE(shipping_address_country,''),
	COALESCE(tax_id,''), COALESCE(vat_id,''), COALESCE(tax_number,''), COALESCE(leitweg_id,''), COALESCE(electronic_address,''), COALESCE(electronic_address_scheme,''),
	COALESCE(notes,''), COALESCE(is_active,TRUE), discount_bp, document_language, created_at, updated_at, anonymized_at`

// Persons and places are searched too; they are what people remember.
const customerSearch = `(company_name ILIKE $%[1]d OR customer_number ILIKE $%[1]d OR email ILIKE $%[1]d OR billing_address_city ILIKE $%[1]d
	OR EXISTS (SELECT 1 FROM contacts p WHERE p.customer_id = customers.id AND p.tenant_id = customers.tenant_id
	           AND (p.first_name || ' ' || p.last_name ILIKE $%[1]d OR p.email ILIKE $%[1]d)))`

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func likePattern(search string) string {
	return "%" + likeEscaper.Replace(strings.TrimSpace(search)) + "%"
}

type CustomerRepo struct {
	pool *pgxpool.Pool
}

// NewCustomerRepo creates a new CustomerRepo.
func NewCustomerRepo(pool *pgxpool.Pool) *CustomerRepo {
	return &CustomerRepo{pool: pool}
}

// scanCustomer scans a single customer row into a domain.Customer, handling nullable columns.
func scanCustomer(row pgx.Row) (*domain.Customer, error) {
	c := &domain.Customer{}
	if err := row.Scan(
		&c.ID, &c.TenantID, &c.CompanyName, &c.CustomerNumber, &c.Email, &c.Phone, &c.Mobile, &c.Website,
		&c.BillingAddressStreet, &c.BillingAddressCity, &c.BillingAddressZip, &c.BillingAddressCountry,
		&c.ShippingAddressStreet, &c.ShippingAddressCity, &c.ShippingAddressZip, &c.ShippingAddressCountry,
		&c.TaxID, &c.VatID, &c.TaxNumber, &c.LeitwegID, &c.ElectronicAddress, &c.ElectronicAddressScheme,
		&c.Notes, &c.IsActive, &c.DiscountBP, &c.DocumentLanguage, &c.CreatedAt, &c.UpdatedAt, &c.AnonymizedAt,
	); err != nil {
		return nil, err
	}
	return c, nil
}

// columnValues are the changeable columns in the order used by Create and Update.
func columnValues(c *domain.Customer) []any {
	values := []any{c.ID, c.TenantID, c.CompanyName}
	for _, text := range []string{
		c.CustomerNumber, c.Email, c.Phone, c.Mobile, c.Website,
		c.BillingAddressStreet, c.BillingAddressCity, c.BillingAddressZip, c.BillingAddressCountry,
		c.ShippingAddressStreet, c.ShippingAddressCity, c.ShippingAddressZip, c.ShippingAddressCountry,
		c.TaxID, c.VatID, c.TaxNumber, c.LeitwegID, c.ElectronicAddress, c.ElectronicAddressScheme, c.Notes,
	} {
		values = append(values, nilIfEmpty(text))
	}
	return append(values, c.IsActive, c.DiscountBP, c.DocumentLanguage)
}

func (r *CustomerRepo) Create(ctx context.Context, customer *domain.Customer) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error { return insertCustomer(ctx, tx, customer) })
}

func insertCustomer(ctx context.Context, tx pgx.Tx, customer *domain.Customer) error {
	query := `
		INSERT INTO customers (
			id, tenant_id, company_name, customer_number, email, phone, mobile, website,
			billing_address_street, billing_address_city, billing_address_zip, billing_address_country,
			shipping_address_street, shipping_address_city, shipping_address_zip, shipping_address_country,
			tax_id, vat_id, tax_number, leitweg_id, electronic_address, electronic_address_scheme, notes, is_active, discount_bp, document_language
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26)
		RETURNING created_at, updated_at`

	err := numberCustomer(ctx, tx, customer)
	if err == nil {
		err = tx.QueryRow(ctx, query, columnValues(customer)...).Scan(&customer.CreatedAt, &customer.UpdatedAt)
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperrors.ErrConflict
		}
		return fmt.Errorf("customer_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a single customer record by primary key scoped to a tenant.
func (r *CustomerRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Customer, error) {
	query := fmt.Sprintf(`SELECT %s FROM customers WHERE id = $1 AND tenant_id = $2`, customerColumns)
	c, err := scanCustomer(r.pool.QueryRow(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("customer_repo: get_by_id: %w", err)
	}
	return c, nil
}

// List returns a filtered, paginated list of customers for a tenant plus total count.
func (r *CustomerRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.CustomerFilter) ([]*domain.Customer, int64, error) {
	conditions := []string{"tenant_id = $1"}
	args := []any{tenantID}
	if filter.IDs != nil {
		args = append(args, filter.IDs)
		conditions = append(conditions, "id = ANY($2)")
	} else {
		args = append(args, !filter.Archived)
		conditions = append(conditions, "COALESCE(is_active,TRUE) = $2")
	}
	if strings.TrimSpace(filter.Search) != "" {
		args = append(args, likePattern(filter.Search))
		conditions = append(conditions, fmt.Sprintf(customerSearch, len(args)))
	}

	where := strings.Join(conditions, " AND ")

	// Count query.
	var total int64
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM customers WHERE %s`, where)
	err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("customer_repo: list count: %w", err)
	}

	// Data query with pagination.
	page := filter.Page
	if page < 1 {
		page = 1
	}
	perPage := filter.PerPage
	if perPage < 1 {
		perPage = 20
	}
	offset := (page - 1) * perPage

	dataQuery := fmt.Sprintf(
		`SELECT %s FROM customers WHERE %s ORDER BY company_name ASC, id LIMIT $%d OFFSET $%d`,
		customerColumns, where, len(args)+1, len(args)+2,
	)
	args = append(args, perPage, offset)

	rows, err := r.pool.Query(ctx, dataQuery, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("customer_repo: list query: %w", err)
	}
	defer rows.Close()

	var items []*domain.Customer
	for rows.Next() {
		c, scanErr := scanCustomer(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("customer_repo: list scan: %w", scanErr)
		}
		items = append(items, c)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("customer_repo: list rows: %w", err)
	}
	return items, total, nil
}

// Update modifies an existing customer record.
func (r *CustomerRepo) Update(ctx context.Context, customer *domain.Customer) error {
	query := `
		UPDATE customers SET
			company_name = $3, customer_number = $4, email = $5, phone = $6, mobile = $7, website = $8,
			billing_address_street = $9, billing_address_city = $10, billing_address_zip = $11, billing_address_country = $12,
			shipping_address_street = $13, shipping_address_city = $14, shipping_address_zip = $15, shipping_address_country = $16,
			tax_id = $17, vat_id = $18, tax_number = $19, leitweg_id = $20, electronic_address = $21, electronic_address_scheme = $22,
			notes = $23, is_active = $24, discount_bp = $25, document_language = $26, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND anonymized_at IS NULL
		RETURNING updated_at`

	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// Nur eine geänderte Nummer wird geprüft: Alte Doppelte dürfen das Bearbeiten nicht verhindern.
		var number string
		err := tx.QueryRow(ctx, `SELECT COALESCE(customer_number,'') FROM customers WHERE id = $1 AND tenant_id = $2`, customer.ID, customer.TenantID).Scan(&number)
		if err != nil {
			return err
		}
		if customer.CustomerNumber != number || number == "" {
			if err := numberCustomer(ctx, tx, customer); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, query, columnValues(customer)...).Scan(&customer.UpdatedAt)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperrors.ErrConflict
		}
		return fmt.Errorf("customer_repo: update: %w", err)
	}
	return nil
}

// Deactivate sets is_active=false for a customer (soft delete).
func (r *CustomerRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE customers SET is_active = FALSE, updated_at = NOW() WHERE id = $1 AND tenant_id = $2 AND is_active = TRUE`,
		id, tenantID,
	)
	if err != nil {
		return fmt.Errorf("customer_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// Search performs an ILIKE search on customer company_name, customer_number, and email with pagination.
// Search finds active customers by name, number, e-mail, place or contact person.
func (r *CustomerRepo) Search(ctx context.Context, tenantID uuid.UUID, query string, page int, perPage int) ([]*domain.Customer, int64, error) {
	return r.List(ctx, tenantID, domain.CustomerFilter{Page: page, PerPage: perPage, Search: query})
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// derefString safely dereferences a *string, returning "" if nil.
func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
