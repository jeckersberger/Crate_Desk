package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

func (r *ShopRepo) locked(ctx context.Context, tenant, id uuid.UUID, change func(pgx.Tx, *domain.ShopOrder) error) (*domain.ShopOrder, error) {
	var result *domain.ShopOrder
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM shop_orders WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id); err != nil {
			return fmt.Errorf("shop_repo: lock order: %w", err)
		}
		order, err := oneShopOrder(ctx, tx, `o.tenant_id=$1 AND o.id=$2`, tenant, id)
		if err != nil {
			return err
		}
		if err := change(tx, order); err != nil {
			return err
		}
		result, err = oneShopOrder(ctx, tx, `o.id=$1`, id)
		return err
	})
	return result, err
}

func update(ctx context.Context, tx pgx.Tx, id uuid.UUID, set string, args ...any) error {
	if _, err := tx.Exec(ctx, `UPDATE shop_orders SET `+set+`, updated_at=NOW() WHERE id=$1`, append([]any{id}, args...)...); err != nil {
		return fmt.Errorf("shop_repo: update order: %w", err)
	}
	return nil
}

// Begin is repeatable: Once a customer or the direct confirmation is recorded,
// a second call continues with it.
func (r *ShopRepo) Begin(ctx context.Context, a domain.ShopAcceptance) (*domain.ShopOrder, error) {
	return r.locked(ctx, a.Tenant, a.Order, func(tx pgx.Tx, order *domain.ShopOrder) error {
		if order.Status == domain.ShopConfirmed && a.Confirm {
			return nil
		}
		if !order.Pending() || order.Status == domain.ShopConfirming && !a.Confirm {
			return domain.ErrShopState
		}
		if order.QuoteID == nil {
			if err := settleCustomer(ctx, tx, order, a); err != nil {
				return err
			}
		}
		if a.Confirm {
			return update(ctx, tx, order.ID, `status='confirming', handled_by=$2`, a.Actor)
		}
		return update(ctx, tx, order.ID, `handled_by=$2`, a.Actor)
	})
}

// settleCustomer never changes an existing customer.
func settleCustomer(ctx context.Context, tx pgx.Tx, order *domain.ShopOrder, a domain.ShopAcceptance) error {
	switch {
	case a.CustomerID != nil:
		var usable bool
		err := tx.QueryRow(ctx, `SELECT COALESCE(is_active,TRUE) AND anonymized_at IS NULL FROM customers WHERE tenant_id=$1 AND id=$2`, a.Tenant, *a.CustomerID).Scan(&usable)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("shop_repo: customer: %w", err)
		}
		if !usable {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Der gewählte Kunde ist nicht mehr verfügbar. Bitte einen anderen wählen.")
		}
		return update(ctx, tx, order.ID, `customer_id=$2`, *a.CustomerID)
	case order.CustomerID != nil:
		return nil
	case a.NewCustomer != nil:
		if err := insertCustomer(ctx, tx, a.NewCustomer); err != nil {
			return err
		}
		if c := a.NewContact; c != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO contacts (id, tenant_id, customer_id, first_name, last_name, email, phone, is_primary) VALUES ($1,$2,$3,$4,$5,$6,$7,TRUE)`,
				c.ID, a.Tenant, a.NewCustomer.ID, c.FirstName, c.LastName, c.Email, c.Phone); err != nil {
				return fmt.Errorf("shop_repo: contact: %w", err)
			}
		}
		return update(ctx, tx, order.ID, `customer_id=$2`, a.NewCustomer.ID)
	}
	return apperrors.Wrap(apperrors.ErrBadRequest, "Bitte einen Kunden wählen oder neu anlegen.")
}

// KeepQuote records the quote of an order; it is no error if the customer has
// withdrawn meanwhile, but the caller learns of it through the state.
func (r *ShopRepo) KeepQuote(ctx context.Context, tenant, id uuid.UUID, quote *domain.ShopQuoteDocument) (*domain.ShopOrder, error) {
	return r.locked(ctx, tenant, id, func(tx pgx.Tx, order *domain.ShopOrder) error {
		if err := update(ctx, tx, id, `quote_id=$2, quote_number=$3`, quote.ID, quote.Number); err != nil || order.Status != domain.ShopOpen {
			return err
		}
		return update(ctx, tx, id, `status='quoted'`)
	})
}

func (r *ShopRepo) KeepProject(ctx context.Context, tenant, id, project uuid.UUID) error {
	_, err := r.locked(ctx, tenant, id, func(tx pgx.Tx, order *domain.ShopOrder) error {
		if order.Status != domain.ShopConfirming && order.Status != domain.ShopConfirmed {
			return domain.ErrShopState
		}
		return update(ctx, tx, id, `project_id=$2`, project)
	})
	return err
}

func (r *ShopRepo) Confirm(ctx context.Context, tenant, id, actor uuid.UUID, message string) (*domain.ShopOrder, error) {
	return r.locked(ctx, tenant, id, func(tx pgx.Tx, order *domain.ShopOrder) error {
		if order.Status == domain.ShopConfirmed {
			return nil
		}
		if order.Status != domain.ShopConfirming || order.ProjectID == nil {
			return domain.ErrShopState
		}
		if err := update(ctx, tx, id, `status='confirmed', closed_at=NOW(), handled_by=$2, message=$3`, actor, message); err != nil {
			return err
		}
		return queueShopMail(ctx, tx, id, domain.ShopMailConfirmed)
	})
}

func (r *ShopRepo) Reject(ctx context.Context, tenant, id, actor uuid.UUID, message string) (*domain.ShopOrder, error) {
	return r.locked(ctx, tenant, id, func(tx pgx.Tx, order *domain.ShopOrder) error {
		if order.Status == domain.ShopRejected {
			return nil
		}
		if !order.Pending() {
			return domain.ErrShopState
		}
		if order.ProjectID != nil {
			return apperrors.Wrap(domain.ErrShopState, "Zu dieser Bestellung gibt es schon ein Projekt. Bitte die Bestätigung abschließen oder das Projekt stornieren.")
		}
		if err := update(ctx, tx, id, `status='rejected', closed_at=NOW(), handled_by=$2, message=$3`, actor, message); err != nil {
			return err
		}
		return queueShopMail(ctx, tx, id, domain.ShopMailRejected)
	})
}
