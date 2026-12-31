package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const quoteSelect = `SELECT id, tenant_id, quote_number, status,
	customer_name, COALESCE(customer_email,''), COALESCE(customer_address,''), project_id, customer_id,
	COALESCE(subject,''), COALESCE(intro_text,''), COALESCE(outro_text,''),
	to_char(quote_date,'YYYY-MM-DD'), COALESCE(to_char(valid_until,'YYYY-MM-DD'),''), vat_rate, kleinunternehmer,
	total_net, total_vat, total_gross, COALESCE(payment_terms_days,0), COALESCE(discount_pct,0), COALESCE(notes,''),
	converted_invoice_id, COALESCE(public_token,''), COALESCE(customer_response,''), COALESCE(customer_response_message,''),
	customer_response_at, issuer_snapshot, language, cash_discount_pct, cash_discount_days, deposit, created_at, updated_at FROM quotes`

// QuoteRepo implements domain.QuoteRepository using PostgreSQL.
type QuoteRepo struct{ db database.DBTX }

func scanQuote(row pgx.Row) (*domain.Quote, error) {
	q := &domain.Quote{}
	var issuer []byte
	err := row.Scan(&q.ID, &q.TenantID, &q.QuoteNumber, &q.Status,
		&q.CustomerName, &q.CustomerEmail, &q.CustomerAddress, &q.ProjectID, &q.CustomerID,
		&q.Subject, &q.IntroText, &q.OutroText, &q.QuoteDate, &q.ValidUntil, &q.VatRate, &q.Kleinunternehmer,
		&q.TotalNet, &q.TotalVat, &q.TotalGross, &q.PaymentTermsDays, &q.DiscountPct, &q.Notes,
		&q.ConvertedInvoiceID, &q.PublicToken, &q.CustomerResponse, &q.CustomerResponseMessage,
		&q.CustomerResponseAt, &issuer, &q.Language, &q.CashDiscountPct, &q.CashDiscountDays, &q.Deposit, &q.CreatedAt, &q.UpdatedAt)
	if err != nil {
		return nil, translate(err)
	}
	q.Issuer, err = decodeIssuer(issuer)
	return q, err
}

func (r *QuoteRepo) Create(ctx context.Context, q *domain.Quote) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO quotes (id, tenant_id, quote_number, status, customer_name, customer_email,
			customer_address, project_id, customer_id, subject, intro_text, outro_text, quote_date, valid_until, vat_rate,
			kleinunternehmer, total_net, total_vat, total_gross, payment_terms_days, discount_pct, notes, language, shop_order_id,
			cash_discount_pct, cash_discount_days, deposit)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,COALESCE($23,'de'),$24,$25,$26,$27) RETURNING created_at, updated_at`,
		q.ID, q.TenantID, q.QuoteNumber, q.Status, q.CustomerName, nilIfEmpty(q.CustomerEmail),
		nilIfEmpty(q.CustomerAddress), q.ProjectID, q.CustomerID, nilIfEmpty(q.Subject), q.IntroText, q.OutroText,
		q.QuoteDate, nilIfEmpty(q.ValidUntil), q.VatRate, q.Kleinunternehmer, q.TotalNet, q.TotalVat, q.TotalGross,
		q.PaymentTermsDays, q.DiscountPct, nilIfEmpty(q.Notes), nilIfEmpty(q.Language), q.ShopOrderID, q.CashDiscountPct, q.CashDiscountDays, q.Deposit).Scan(&q.CreatedAt, &q.UpdatedAt))
}

func (r *QuoteRepo) FindByShopOrder(ctx context.Context, tenantID, orderID uuid.UUID) (*domain.Quote, error) {
	if _, err := r.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "shop-order:"+tenantID.String()+orderID.String()); err != nil {
		return nil, translate(err)
	}
	var id uuid.UUID
	err := r.db.QueryRow(ctx, `SELECT id FROM quotes WHERE tenant_id=$1 AND shop_order_id=$2`, tenantID, orderID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, translate(err)
	}
	return r.GetByID(ctx, id, tenantID)
}

func (r *QuoteRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Quote, error) {
	return scanQuote(r.db.QueryRow(ctx, quoteSelect+` WHERE id=$1 AND tenant_id=$2`, id, tenantID))
}

func (r *QuoteRepo) GetByIDForUpdate(ctx context.Context, id, tenantID uuid.UUID) (*domain.Quote, error) {
	return scanQuote(r.db.QueryRow(ctx, quoteSelect+` WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenantID))
}

// GetByPublicToken ist der einzige Zugriff ohne Firma; der Zufallsschlüssel ist die Berechtigung.
func (r *QuoteRepo) GetByPublicToken(ctx context.Context, token string) (*domain.Quote, error) {
	return scanQuote(r.db.QueryRow(ctx, quoteSelect+` WHERE public_token=$1`, token))
}

func (r *QuoteRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.QuoteFilter) ([]*domain.Quote, int64, error) {
	where, args := "tenant_id=$1", []any{tenantID}
	add := func(condition string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(condition, "?", fmt.Sprintf("$%d", len(args)))
	}
	if filter.Status != "" {
		add("status=?", filter.Status)
	}
	if filter.ProjectID != nil {
		add("project_id=?", *filter.ProjectID)
	}
	if filter.CustomerID != nil {
		add("customer_id=?", *filter.CustomerID)
	}
	if filter.Query != "" {
		add("(quote_number ILIKE ? OR customer_name ILIKE ? OR subject ILIKE ?)", "%"+likeEscaper.Replace(filter.Query)+"%")
	}
	var total int64
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM quotes WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	limit, offset := pageBounds(filter.Page, filter.PerPage)
	rows, err := r.db.Query(ctx, fmt.Sprintf(`%s WHERE %s ORDER BY created_at DESC, id LIMIT %d OFFSET %d`, quoteSelect, where, limit, offset), args...)
	items, err := collect(rows, err, scanQuote)
	return items, total, err
}

func (r *QuoteRepo) Update(ctx context.Context, q *domain.Quote) error {
	issuer, err := encodeIssuer(q.Issuer)
	if err != nil {
		return err
	}
	return translate(r.db.QueryRow(ctx, `UPDATE quotes SET status=$3, customer_name=$4, customer_email=$5, customer_address=$6,
			project_id=$7, customer_id=$8, subject=$9, intro_text=$10, outro_text=$11, quote_date=$12, valid_until=$13,
			vat_rate=$14, kleinunternehmer=$15, total_net=$16, total_vat=$17, total_gross=$18, payment_terms_days=$19,
			discount_pct=$20, notes=$21, converted_invoice_id=$22, public_token=$23, customer_response=$24,
			customer_response_message=$25, customer_response_at=$26, issuer_snapshot=$27::jsonb,
			language=COALESCE($28,'de'), cash_discount_pct=$29, cash_discount_days=$30, deposit=$31
		WHERE id=$1 AND tenant_id=$2 RETURNING updated_at`,
		q.ID, q.TenantID, q.Status, q.CustomerName, nilIfEmpty(q.CustomerEmail), nilIfEmpty(q.CustomerAddress),
		q.ProjectID, q.CustomerID, nilIfEmpty(q.Subject), q.IntroText, q.OutroText, q.QuoteDate, nilIfEmpty(q.ValidUntil),
		q.VatRate, q.Kleinunternehmer, q.TotalNet, q.TotalVat, q.TotalGross, q.PaymentTermsDays,
		q.DiscountPct, nilIfEmpty(q.Notes), q.ConvertedInvoiceID, nilIfEmpty(q.PublicToken), nilIfEmpty(q.CustomerResponse),
		nilIfEmpty(q.CustomerResponseMessage), q.CustomerResponseAt, issuer, nilIfEmpty(q.Language), q.CashDiscountPct, q.CashDiscountDays, q.Deposit).Scan(&q.UpdatedAt))
}

func (r *QuoteRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	return exec(ctx, r.db, `DELETE FROM quotes WHERE id=$1 AND tenant_id=$2 AND status='draft'`, id, tenantID)
}

func (r *QuoteRepo) ExpireSent(ctx context.Context, tenantID uuid.UUID, today string) error {
	_, err := r.db.Exec(ctx, `UPDATE quotes SET status='expired' WHERE tenant_id=$1 AND status='sent' AND valid_until < $2::date`, tenantID, today)
	return err
}

func (r *QuoteRepo) Respond(ctx context.Context, token, response, message, today string) (bool, error) {
	tag, err := r.db.Exec(ctx, `UPDATE quotes SET status=$2::varchar, customer_response=$2::varchar, customer_response_message=$3, customer_response_at=NOW()
		WHERE public_token=$1 AND status='sent' AND customer_response IS NULL AND (valid_until IS NULL OR valid_until >= $4::date)`,
		token, response, nilIfEmpty(message), today)
	return err == nil && tag.RowsAffected() == 1, err
}

func (r *QuoteRepo) ClearConversion(ctx context.Context, invoiceID, tenantID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE quotes SET converted_invoice_id=NULL WHERE converted_invoice_id=$1 AND tenant_id=$2`, invoiceID, tenantID)
	return err
}
