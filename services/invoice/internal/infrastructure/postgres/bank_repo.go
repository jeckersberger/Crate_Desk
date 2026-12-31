package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const bankSelect = `SELECT b.id, b.tenant_id, to_char(b.booking_date,'YYYY-MM-DD'), COALESCE(to_char(b.value_date,'YYYY-MM-DD'),''), b.amount,
	COALESCE(b.currency,'EUR'), COALESCE(b.reference,''), COALESCE(b.counterparty_name,''), COALESCE(b.counterparty_iban,''),
	b.matched_invoice_id, COALESCE(b.match_confidence,'none'), COALESCE(b.import_source,''), b.import_batch_id, b.created_at,
	COALESCE(i.invoice_number,''), COALESCE(i.customer_name,'')
	FROM bank_transactions b LEFT JOIN invoices i ON i.id=b.matched_invoice_id AND i.tenant_id=b.tenant_id`

// BankRepo implements domain.BankRepository using PostgreSQL.
type BankRepo struct{ db database.DBTX }

func scanBank(row pgx.Row) (*domain.BankTransaction, error) {
	tx := &domain.BankTransaction{}
	err := row.Scan(&tx.ID, &tx.TenantID, &tx.BookingDate, &tx.ValueDate, &tx.Amount, &tx.Currency, &tx.Reference,
		&tx.CounterpartyName, &tx.CounterpartyIBAN, &tx.MatchedInvoiceID, &tx.MatchConfidence, &tx.ImportSource,
		&tx.ImportBatchID, &tx.CreatedAt, &tx.MatchedInvoiceNumber, &tx.MatchedCustomerName)
	return tx, translate(err)
}

func (r *BankRepo) Create(ctx context.Context, tx *domain.BankTransaction) (bool, error) {
	err := r.db.QueryRow(ctx, `INSERT INTO bank_transactions (id, tenant_id, booking_date, value_date, amount, currency, reference,
			counterparty_name, counterparty_iban, match_confidence, import_source, import_batch_id, fingerprint)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT (tenant_id, fingerprint) DO NOTHING RETURNING created_at`,
		tx.ID, tx.TenantID, tx.BookingDate, nilIfEmpty(tx.ValueDate), tx.Amount, tx.Currency, nilIfEmpty(tx.Reference),
		nilIfEmpty(tx.CounterpartyName), nilIfEmpty(tx.CounterpartyIBAN), tx.MatchConfidence, tx.ImportSource,
		tx.ImportBatchID, tx.Fingerprint).Scan(&tx.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, translate(err)
}

func (r *BankRepo) GetForUpdate(ctx context.Context, id, tenantID uuid.UUID) (*domain.BankTransaction, error) {
	return scanBank(r.db.QueryRow(ctx, bankSelect+` WHERE b.id=$1 AND b.tenant_id=$2 FOR UPDATE OF b`, id, tenantID))
}

// List filtert nach bestätigten (true) oder noch offenen (false) Buchungen.
func (r *BankRepo) List(ctx context.Context, tenantID uuid.UUID, matched *bool, limit int) ([]*domain.BankTransaction, error) {
	where := "b.tenant_id=$1"
	if matched != nil && *matched {
		where += " AND b.match_confidence='confirmed'"
	} else if matched != nil {
		where += " AND COALESCE(b.match_confidence,'none')<>'confirmed'"
	}
	rows, err := r.db.Query(ctx, fmt.Sprintf(`%s WHERE %s ORDER BY b.booking_date DESC, b.created_at DESC, b.id LIMIT %d`, bankSelect, where, limit), tenantID)
	return collect(rows, err, scanBank)
}

func (r *BankRepo) UpdateMatch(ctx context.Context, id, tenantID uuid.UUID, invoiceID *uuid.UUID, confidence string) error {
	return exec(ctx, r.db, `UPDATE bank_transactions SET matched_invoice_id=$3, match_confidence=$4 WHERE id=$1 AND tenant_id=$2`,
		id, tenantID, invoiceID, confidence)
}

// ListBetween liefert, was der Abgleich neuer Auszüge mit vorhandenen Buchungen braucht.
func (r *BankRepo) ListBetween(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.BankTransaction, error) {
	rows, err := r.db.Query(ctx, `SELECT id, to_char(booking_date,'YYYY-MM-DD'), amount, COALESCE(currency,'EUR'), COALESCE(reference,''),
			COALESCE(counterparty_name,''), COALESCE(counterparty_iban,''), fingerprint
		FROM bank_transactions WHERE tenant_id=$1 AND booking_date BETWEEN $2 AND $3 ORDER BY created_at, id`, tenantID, from, to)
	return collect(rows, err, func(row pgx.Row) (*domain.BankTransaction, error) {
		tx := &domain.BankTransaction{TenantID: tenantID}
		return tx, translate(row.Scan(&tx.ID, &tx.BookingDate, &tx.Amount, &tx.Currency, &tx.Reference, &tx.CounterpartyName, &tx.CounterpartyIBAN, &tx.Fingerprint))
	})
}
