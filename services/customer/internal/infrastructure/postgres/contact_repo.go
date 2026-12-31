package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const contactColumns = `
	id, tenant_id, customer_id, first_name, last_name, email, phone, mobile,
	position, is_primary, notes, created_at, updated_at`

type ContactRepo struct {
	pool *pgxpool.Pool
}

func NewContactRepo(pool *pgxpool.Pool) *ContactRepo {
	return &ContactRepo{pool: pool}
}

func scanContact(row pgx.Row) (*domain.Contact, error) {
	c := &domain.Contact{}
	var (
		email    *string
		phone    *string
		mobile   *string
		position *string
		notes    *string
	)

	err := row.Scan(
		&c.ID, &c.TenantID, &c.CustomerID, &c.FirstName, &c.LastName,
		&email, &phone, &mobile, &position, &c.IsPrimary, &notes,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	c.Email = derefString(email)
	c.Phone = derefString(phone)
	c.Mobile = derefString(mobile)
	c.Position = derefString(position)
	c.Notes = derefString(notes)

	return c, nil
}

// inTx runs work in a transaction and leaves only this contact marked as main contact.
func (r *ContactRepo) inTx(ctx context.Context, contact *domain.Contact, work func(pgx.Tx) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("contact_repo: begin: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := work(tx); err != nil {
		return err
	}
	if contact.IsPrimary {
		if _, err := tx.Exec(ctx,
			`UPDATE contacts SET is_primary = FALSE WHERE tenant_id = $1 AND customer_id = $2 AND id <> $3 AND is_primary`,
			contact.TenantID, contact.CustomerID, contact.ID); err != nil {
			return fmt.Errorf("contact_repo: primary: %w", err)
		}
	}
	return tx.Commit(ctx)
}

func (r *ContactRepo) Create(ctx context.Context, contact *domain.Contact) error {
	// The customer must belong to the same tenant; the foreign key alone does not check that.
	query := `
		INSERT INTO contacts (
			id, tenant_id, customer_id, first_name, last_name, email, phone, mobile,
			position, is_primary, notes
		) SELECT $1, c.tenant_id, c.id, $4, $5, $6, $7, $8, $9, $10, $11
		    FROM customers c WHERE c.tenant_id = $2 AND c.id = $3 AND c.anonymized_at IS NULL FOR SHARE
		RETURNING created_at, updated_at`

	return r.inTx(ctx, contact, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, query,
			contact.ID, contact.TenantID, contact.CustomerID,
			contact.FirstName, contact.LastName,
			nilIfEmpty(contact.Email), nilIfEmpty(contact.Phone), nilIfEmpty(contact.Mobile),
			nilIfEmpty(contact.Position), contact.IsPrimary, nilIfEmpty(contact.Notes),
		).Scan(&contact.CreatedAt, &contact.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Kunde existiert nicht")
		}
		if err != nil {
			return fmt.Errorf("contact_repo: create: %w", err)
		}
		return nil
	})
}

func (r *ContactRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Contact, error) {
	query := fmt.Sprintf(`SELECT %s FROM contacts WHERE id = $1 AND tenant_id = $2`, contactColumns)
	c, err := scanContact(r.pool.QueryRow(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("contact_repo: get_by_id: %w", err)
	}
	return c, nil
}

func (r *ContactRepo) ListByCustomer(ctx context.Context, customerID uuid.UUID, tenantID uuid.UUID) ([]*domain.Contact, error) {
	query := fmt.Sprintf(`SELECT %s FROM contacts WHERE customer_id = $1 AND tenant_id = $2 ORDER BY is_primary DESC, last_name ASC`, contactColumns)
	rows, err := r.pool.Query(ctx, query, customerID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("contact_repo: list_by_customer query: %w", err)
	}
	defer rows.Close()

	var items []*domain.Contact
	for rows.Next() {
		c, scanErr := scanContact(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("contact_repo: list_by_customer scan: %w", scanErr)
		}
		items = append(items, c)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("contact_repo: list_by_customer rows: %w", err)
	}
	return items, nil
}

func (r *ContactRepo) Update(ctx context.Context, contact *domain.Contact) error {
	query := `
		UPDATE contacts SET
			first_name = $3, last_name = $4, email = $5, phone = $6, mobile = $7,
			position = $8, is_primary = $9, notes = $10,
			updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2
		RETURNING updated_at`

	return r.inTx(ctx, contact, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, query,
			contact.ID, contact.TenantID,
			contact.FirstName, contact.LastName,
			nilIfEmpty(contact.Email), nilIfEmpty(contact.Phone), nilIfEmpty(contact.Mobile),
			nilIfEmpty(contact.Position), contact.IsPrimary, nilIfEmpty(contact.Notes),
		).Scan(&contact.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("contact_repo: update: %w", err)
		}
		return nil
	})
}

func (r *ContactRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM contacts WHERE id = $1 AND tenant_id = $2`,
		id, tenantID,
	)
	if err != nil {
		return fmt.Errorf("contact_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}
