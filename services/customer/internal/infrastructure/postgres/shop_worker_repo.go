package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ClaimMails never returns a message twice: after a crash it counts as sent.
func (r *ShopRepo) ClaimMails(ctx context.Context) ([]domain.ShopMail, error) {
	mails := []domain.ShopMail{}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE shop_mails SET state='sending' WHERE (order_id, kind) IN (
			SELECT order_id, kind FROM shop_mails WHERE state='pending' AND next_at<=NOW() ORDER BY next_at LIMIT 20 FOR UPDATE SKIP LOCKED)
			RETURNING order_id, kind`)
		if err != nil {
			return fmt.Errorf("shop_repo: claim mails: %w", err)
		}
		type claim struct {
			ID   uuid.UUID
			Kind string
		}
		claims, err := pgx.CollectRows(rows, pgx.RowToStructByPos[claim])
		if err != nil {
			return fmt.Errorf("shop_repo: claim mails: %w", err)
		}
		for _, claim := range claims {
			order, err := oneShopOrder(ctx, tx, `o.id=$1`, claim.ID)
			if err != nil {
				return err
			}
			mails = append(mails, domain.ShopMail{Order: *order, Kind: claim.Kind})
		}
		return nil
	})
	return mails, err
}

// FinishMail keeps trying for a day, then the message is given up.
func (r *ShopRepo) FinishMail(ctx context.Context, order uuid.UUID, kind string, sent, retry bool) error {
	_, err := r.pool.Exec(ctx, `UPDATE shop_mails SET next_at=NOW()+INTERVAL '15 minutes',
		state=CASE WHEN $3 THEN 'sent' WHEN $4 AND created_at>NOW()-INTERVAL '1 day' THEN 'pending' ELSE 'failed' END
		WHERE order_id=$1 AND kind=$2`, order, kind, sent, retry)
	if err != nil {
		return fmt.Errorf("shop_repo: finish mail: %w", err)
	}
	return nil
}

func (r *ShopRepo) OpenNotices(ctx context.Context) ([]domain.ShopNotice, error) {
	rows, err := r.pool.Query(ctx, `SELECT o.id, o.tenant_id, o.number, o.notice, o.starts_at, o.ends_at,
		(SELECT COUNT(*) FROM shop_order_items i WHERE i.order_id=o.id) FROM shop_orders o WHERE o.notice<>'' ORDER BY o.updated_at LIMIT 100`)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: notices: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (n domain.ShopNotice, err error) {
		err = row.Scan(&n.OrderID, &n.TenantID, &n.Number, &n.Kind, &n.StartsAt, &n.EndsAt, &n.Positions)
		return n, err
	})
}

func (r *ShopRepo) NoticeSent(ctx context.Context, n domain.ShopNotice) error {
	if _, err := r.pool.Exec(ctx, `UPDATE shop_orders SET notice='' WHERE id=$1 AND notice=$2`, n.OrderID, n.Kind); err != nil {
		return fmt.Errorf("shop_repo: notice sent: %w", err)
	}
	return nil
}

// removePerson clears everything about the person; number, positions and amounts stay for the statistics.
const removePerson = `name='Anonymisiert', company='', email='', phone='', street='', zip='', city='', country='',
	delivery_street='', delivery_zip='', delivery_city='', delivery_km=NULL, remark='', message='', internal_note='', token=NULL, anonymized_at=NOW(), updated_at=NOW()`

func (r *ShopRepo) Expire(ctx context.Context) (int64, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE shop_orders o SET `+removePerson+` FROM shop_settings s
		WHERE s.tenant_id=o.tenant_id AND o.anonymized_at IS NULL AND o.status IN ('rejected','cancelled')
		AND o.closed_at < NOW() - s.retention_days * INTERVAL '1 day'`)
	if err != nil {
		return 0, fmt.Errorf("shop_repo: expire: %w", err)
	}
	return tag.RowsAffected(), nil
}

// personOrders: An order belongs to its customer. Before that, only the e-mail address tells whose it is.
const personOrders = `o.tenant_id=$1 AND o.anonymized_at IS NULL AND (
	($4 AND o.customer_id=$2) OR ($3<>'' AND lower(o.email)=lower($3) AND (o.customer_id IS NULL OR o.customer_id=$2)))`

func (r *ShopRepo) PersonOrders(ctx context.Context, tenant, customer uuid.UUID, email string, wholeCustomer bool) ([]domain.ShopOrder, error) {
	return r.query(ctx, personOrders+` ORDER BY o.created_at, o.id`, tenant, customer, email, wholeCustomer)
}

// AnonymizePerson removes a contact person from the orders; for a whole customer
// this happens together with the customer.
func (r *ShopRepo) AnonymizePerson(ctx context.Context, tenant, customer uuid.UUID, email string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		return anonymizeShopOrders(ctx, tx, tenant, customer, email, false)
	})
}
