package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const invoiceSelect = `SELECT i.id, i.tenant_id, COALESCE(i.invoice_number,''), i.invoice_type, i.status,
	i.customer_name, COALESCE(i.customer_email,''), COALESCE(i.customer_address,''),
	to_char(i.invoice_date,'YYYY-MM-DD'), COALESCE(to_char(i.due_date,'YYYY-MM-DD'),''), i.vat_rate, i.kleinunternehmer,
	i.total_net, i.total_vat, i.total_gross, i.amount_paid,
	COALESCE(i.notes,''), COALESCE(i.hash,''), COALESCE(i.previous_hash,''), i.finalized_at,
	COALESCE(i.issuer_tax_number,''), COALESCE(i.issuer_vat_id,''), COALESCE(to_char(i.performance_date,'YYYY-MM-DD'),''),
	COALESCE(i.customer_vat_id,''), i.is_reverse_charge, i.original_invoice_id, COALESCE(i.cancellation_reason,''),
	(SELECT r.id FROM invoices r WHERE r.original_invoice_id = i.id AND r.tenant_id = i.tenant_id
		AND r.invoice_type = 'reversal' AND r.status <> 'draft' ORDER BY r.created_at LIMIT 1),
	i.partial_percentage, i.project_id, i.customer_id, i.quote_id, i.discount_pct, i.sent_at, i.issuer_snapshot,
	i.created_at, i.updated_at,
	COALESCE(i.e_invoice_format,''), COALESCE(i.customer_street,''), COALESCE(i.customer_address_extra,''), COALESCE(i.customer_zip,''),
	COALESCE(i.customer_city,''), COALESCE(i.customer_country,''), COALESCE(i.customer_electronic_address,''),
	COALESCE(i.customer_electronic_address_scheme,''), COALESCE(i.leitweg_id,''), COALESCE(i.customer_reference,''),
	COALESCE(i.purchase_order_number,''), i.payment_means_code, COALESCE(i.tax_exemption_category,''),
	COALESCE(i.tax_exemption_reason,''), COALESCE(i.tax_note,''), i.deductions, i.amount_credited, i.language,
	i.cash_discount_pct, i.cash_discount_days, i.amount_discounted FROM invoices i`

// InvoiceRepo implementiert domain.InvoiceRepository.
type InvoiceRepo struct{ db database.DBTX }

func scanInvoice(row pgx.Row) (*domain.Invoice, error) {
	inv := &domain.Invoice{}
	var issuer, deductions []byte
	err := row.Scan(&inv.ID, &inv.TenantID, &inv.InvoiceNumber, &inv.InvoiceType, &inv.Status,
		&inv.CustomerName, &inv.CustomerEmail, &inv.CustomerAddress,
		&inv.InvoiceDate, &inv.DueDate, &inv.VatRate, &inv.Kleinunternehmer,
		&inv.TotalNet, &inv.TotalVat, &inv.TotalGross, &inv.AmountPaid,
		&inv.Notes, &inv.Hash, &inv.PreviousHash, &inv.FinalizedAt,
		&inv.IssuerTaxNumber, &inv.IssuerVatID, &inv.PerformanceDate,
		&inv.CustomerVatID, &inv.IsReverseCharge, &inv.OriginalInvoiceID, &inv.CancellationReason,
		&inv.ReversalInvoiceID, &inv.PartialPercentage, &inv.ProjectID, &inv.CustomerID, &inv.QuoteID,
		&inv.DiscountPct, &inv.SentAt, &issuer, &inv.CreatedAt, &inv.UpdatedAt,
		&inv.EInvoiceFormat, &inv.CustomerStreet, &inv.CustomerAddressExtra, &inv.CustomerZip,
		&inv.CustomerCity, &inv.CustomerCountry, &inv.CustomerElectronicAddress,
		&inv.CustomerElectronicAddressScheme, &inv.LeitwegID, &inv.CustomerReference,
		&inv.PurchaseOrderNumber, &inv.PaymentMeansCode, &inv.TaxExemptionCategory,
		&inv.TaxExemptionReason, &inv.TaxNote, &deductions, &inv.AmountCredited, &inv.Language,
		&inv.CashDiscountPct, &inv.CashDiscountDays, &inv.AmountDiscounted)
	if err != nil {
		return nil, translate(err)
	}
	if deductions != nil {
		if err := json.Unmarshal(deductions, &inv.Deductions); err != nil {
			return nil, fmt.Errorf("decode deductions: %w", err)
		}
	}
	inv.Issuer, err = decodeIssuer(issuer)
	return inv, err
}

func decodeIssuer(raw []byte) (*domain.Issuer, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	issuer := &domain.Issuer{}
	if err := json.Unmarshal(raw, issuer); err != nil {
		return nil, fmt.Errorf("decode issuer snapshot: %w", err)
	}
	return issuer, nil
}

func encodeIssuer(issuer *domain.Issuer) (*string, error) {
	if issuer == nil {
		return nil, nil
	}
	raw, err := json.Marshal(issuer)
	if err != nil {
		return nil, err
	}
	text := string(raw)
	return &text, nil
}

func encodeDeductions(deductions []domain.Deduction) (*string, error) {
	if len(deductions) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(deductions)
	text := string(raw)
	return &text, err
}

// eInvoiceArgs sind die Werte der Spalten aus Migration 012 und der Sprache in fester Reihenfolge.
func eInvoiceArgs(data domain.EInvoiceData) []any {
	return []any{nilIfEmpty(data.EInvoiceFormat), nilIfEmpty(data.CustomerStreet), nilIfEmpty(data.CustomerAddressExtra),
		nilIfEmpty(data.CustomerZip), nilIfEmpty(data.CustomerCity), nilIfEmpty(data.CustomerCountry),
		nilIfEmpty(data.CustomerElectronicAddress), nilIfEmpty(data.CustomerElectronicAddressScheme), nilIfEmpty(data.LeitwegID),
		nilIfEmpty(data.CustomerReference), nilIfEmpty(data.PurchaseOrderNumber), nilIfEmpty(data.PaymentMeansCode),
		nilIfEmpty(data.TaxExemptionCategory), nilIfEmpty(data.TaxExemptionReason), nilIfEmpty(data.Language)}
}

func (r *InvoiceRepo) Create(ctx context.Context, inv *domain.Invoice) error {
	deductions, err := encodeDeductions(inv.Deductions)
	if err != nil {
		return err
	}
	err = r.db.QueryRow(ctx, `INSERT INTO invoices (id, tenant_id, invoice_number, invoice_type, status,
			customer_name, customer_email, customer_address, invoice_date, due_date, vat_rate, kleinunternehmer,
			total_net, total_vat, total_gross, notes, performance_date, customer_vat_id, is_reverse_charge,
			original_invoice_id, cancellation_reason, partial_percentage, project_id, customer_id, quote_id, discount_pct,
			e_invoice_format, customer_street, customer_address_extra, customer_zip, customer_city, customer_country,
			customer_electronic_address, customer_electronic_address_scheme, leitweg_id, customer_reference,
			purchase_order_number, payment_means_code, tax_exemption_category, tax_exemption_reason, language, deductions,
			cash_discount_pct, cash_discount_days)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,
			$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,COALESCE($38,'58'),$39,$40,COALESCE($41,'de'),$42::jsonb,$43,$44)
		RETURNING created_at, updated_at`, append(append([]any{
		inv.ID, inv.TenantID, nilIfEmpty(inv.InvoiceNumber), inv.InvoiceType, inv.Status,
		inv.CustomerName, nilIfEmpty(inv.CustomerEmail), nilIfEmpty(inv.CustomerAddress), inv.InvoiceDate,
		nilIfEmpty(inv.DueDate), inv.VatRate, inv.Kleinunternehmer, inv.TotalNet, inv.TotalVat, inv.TotalGross,
		nilIfEmpty(inv.Notes), nilIfEmpty(inv.PerformanceDate), nilIfEmpty(inv.CustomerVatID), inv.IsReverseCharge,
		inv.OriginalInvoiceID, nilIfEmpty(inv.CancellationReason), inv.PartialPercentage, inv.ProjectID,
		inv.CustomerID, inv.QuoteID, inv.DiscountPct}, eInvoiceArgs(inv.EInvoiceData)...), deductions, inv.CashDiscountPct, inv.CashDiscountDays)...,
	).Scan(&inv.CreatedAt, &inv.UpdatedAt)
	return translate(err)
}

func (r *InvoiceRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Invoice, error) {
	return scanInvoice(r.db.QueryRow(ctx, invoiceSelect+` WHERE i.id = $1 AND i.tenant_id = $2`, id, tenantID))
}

// GetByIDForUpdate liest die Rechnung mit Zeilensperre für zusammengehörige Änderungen.
func (r *InvoiceRepo) GetByIDForUpdate(ctx context.Context, id, tenantID uuid.UUID) (*domain.Invoice, error) {
	return scanInvoice(r.db.QueryRow(ctx, invoiceSelect+` WHERE i.id = $1 AND i.tenant_id = $2 FOR UPDATE OF i`, id, tenantID))
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (r *InvoiceRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.InvoiceFilter) ([]*domain.Invoice, int64, error) {
	where, args := "i.tenant_id = $1", []any{tenantID}
	add := func(condition string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(condition, "?", fmt.Sprintf("$%d", len(args)))
	}
	switch filter.Status {
	case "":
	case "open", domain.StatusOverdue:
		add("i.invoice_type = ANY(?)", domain.PayableTypes)
		add("i.status = ANY(?) AND i.total_gross > i.amount_paid + i.amount_credited + i.amount_discounted", domain.OpenStatuses)
		if filter.Status == domain.StatusOverdue {
			add("i.due_date < ?::date", filter.Today)
		}
	default:
		add("i.status = ?", filter.Status)
	}
	if filter.ProjectID != nil {
		add("i.project_id = ?", *filter.ProjectID)
	}
	if filter.CustomerID != nil {
		add("i.customer_id = ?", *filter.CustomerID)
	}
	if filter.From != "" {
		add("i.invoice_date >= ?::date", filter.From)
	}
	if filter.To != "" {
		add("i.invoice_date <= ?::date", filter.To)
	}
	if filter.Query != "" {
		add("(i.invoice_number ILIKE ? OR i.customer_name ILIKE ? OR i.customer_email ILIKE ?)", "%"+likeEscaper.Replace(filter.Query)+"%")
	}
	var total int64
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM invoices i WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	limit, offset := pageBounds(filter.Page, filter.PerPage)
	rows, err := r.db.Query(ctx, fmt.Sprintf(`%s WHERE %s ORDER BY i.created_at DESC, i.id LIMIT %d OFFSET %d`, invoiceSelect, where, limit, offset), args...)
	items, err := collect(rows, err, scanInvoice)
	return items, total, err
}

// Update schreibt alle Inhaltsfelder; bei abgeschlossenen Rechnungen verweigert
// die Datenbank die Änderung.
func (r *InvoiceRepo) Update(ctx context.Context, inv *domain.Invoice) error {
	issuer, err := encodeIssuer(inv.Issuer)
	if err != nil {
		return err
	}
	deductions, err := encodeDeductions(inv.Deductions)
	if err != nil {
		return err
	}
	err = r.db.QueryRow(ctx, `UPDATE invoices SET invoice_number=$3, status=$4,
			customer_name=$5, customer_email=$6, customer_address=$7, invoice_date=$8, due_date=$9, vat_rate=$10,
			kleinunternehmer=$11, total_net=$12, total_vat=$13, total_gross=$14, notes=$15, hash=$16, previous_hash=$17,
			finalized_at=$18, issuer_tax_number=$19, issuer_vat_id=$20, performance_date=$21, customer_vat_id=$22,
			is_reverse_charge=$23, project_id=$24, customer_id=$25, discount_pct=$26, issuer_snapshot=$27::jsonb,
			tax_note=$28, e_invoice_xml=$29, e_invoice_format=$30, customer_street=$31, customer_address_extra=$32,
			customer_zip=$33, customer_city=$34, customer_country=$35, customer_electronic_address=$36,
			customer_electronic_address_scheme=$37, leitweg_id=$38, customer_reference=$39, purchase_order_number=$40,
			payment_means_code=COALESCE($41,'58'), tax_exemption_category=$42, tax_exemption_reason=$43,
			language=COALESCE($44,'de'), deductions=$45::jsonb,
			cash_discount_pct=$46, cash_discount_days=$47
		WHERE id=$1 AND tenant_id=$2 RETURNING updated_at`, append(append([]any{
		inv.ID, inv.TenantID, nilIfEmpty(inv.InvoiceNumber), inv.Status,
		inv.CustomerName, nilIfEmpty(inv.CustomerEmail), nilIfEmpty(inv.CustomerAddress), inv.InvoiceDate,
		nilIfEmpty(inv.DueDate), inv.VatRate, inv.Kleinunternehmer, inv.TotalNet, inv.TotalVat, inv.TotalGross,
		nilIfEmpty(inv.Notes), nilIfEmpty(inv.Hash), nilIfEmpty(inv.PreviousHash), inv.FinalizedAt,
		nilIfEmpty(inv.IssuerTaxNumber), nilIfEmpty(inv.IssuerVatID), nilIfEmpty(inv.PerformanceDate),
		nilIfEmpty(inv.CustomerVatID), inv.IsReverseCharge, inv.ProjectID, inv.CustomerID, inv.DiscountPct, issuer,
		nilIfEmpty(inv.TaxNote), nilIfEmpty(string(inv.EInvoiceXML))}, eInvoiceArgs(inv.EInvoiceData)...), deductions, inv.CashDiscountPct, inv.CashDiscountDays)...,
	).Scan(&inv.UpdatedAt)
	return translate(err)
}

// EInvoiceXML liest das beim Abschluss gespeicherte XML.
func (r *InvoiceRepo) EInvoiceXML(ctx context.Context, id, tenantID uuid.UUID) ([]byte, error) {
	var xml string
	err := r.db.QueryRow(ctx, `SELECT COALESCE(e_invoice_xml,'') FROM invoices WHERE id=$1 AND tenant_id=$2`, id, tenantID).Scan(&xml)
	return []byte(xml), translate(err)
}

func (r *InvoiceRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	return exec(ctx, r.db, `DELETE FROM invoices WHERE id=$1 AND tenant_id=$2 AND status='draft' AND invoice_number IS NULL`, id, tenantID)
}

// MarkSent merkt den Versand vor; der Status wechselt nur von "finalized".
func (r *InvoiceRepo) MarkSent(ctx context.Context, id, tenantID uuid.UUID) error {
	return exec(ctx, r.db, `UPDATE invoices SET sent_at=NOW(), status=CASE WHEN status='finalized' THEN 'sent' ELSE status END
		WHERE id=$1 AND tenant_id=$2 AND status NOT IN ('draft','cancelled')`, id, tenantID)
}

func (r *InvoiceRepo) UpdateStatus(ctx context.Context, id, tenantID uuid.UUID, status string) error {
	return exec(ctx, r.db, `UPDATE invoices SET status=$3 WHERE id=$1 AND tenant_id=$2`, id, tenantID, status)
}

func (r *InvoiceRepo) UpdatePaid(ctx context.Context, inv *domain.Invoice) error {
	return exec(ctx, r.db, `UPDATE invoices SET amount_paid=$3, amount_discounted=$4, status=$5 WHERE id=$1 AND tenant_id=$2`,
		inv.ID, inv.TenantID, inv.AmountPaid, inv.AmountDiscounted, inv.Status)
}

func (r *InvoiceRepo) LockChain(ctx context.Context, tenantID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('invoice-chain:' || $1::text, 0))`, tenantID)
	return err
}

// GetLastHash liefert das letzte Glied der Kette samt Abschlusszeit.
func (r *InvoiceRepo) GetLastHash(ctx context.Context, tenantID uuid.UUID) (hash string, finalizedAt time.Time, err error) {
	err = r.db.QueryRow(ctx, `SELECT hash, finalized_at FROM invoices WHERE tenant_id=$1 AND hash IS NOT NULL
		AND finalized_at IS NOT NULL ORDER BY finalized_at DESC LIMIT 1`, tenantID).Scan(&hash, &finalizedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return hash, finalizedAt, err
}

func (r *InvoiceRepo) UpdateCredited(ctx context.Context, id, tenantID uuid.UUID, amount int64, status string) error {
	return exec(ctx, r.db, `UPDATE invoices SET amount_credited=$3, status=$4 WHERE id=$1 AND tenant_id=$2`, id, tenantID, amount, status)
}

func (r *InvoiceRepo) SumPartialPercentage(ctx context.Context, originalID, tenantID uuid.UUID) (int, error) {
	sum := 0
	err := r.db.QueryRow(ctx, `SELECT COALESCE(SUM(partial_percentage),0) FROM invoices
		WHERE original_invoice_id=$1 AND tenant_id=$2 AND invoice_type='partial' AND status<>'cancelled'`, originalID, tenantID).Scan(&sum)
	return sum, err
}
