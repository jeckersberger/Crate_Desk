package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

const expenseColumns = `
	e.id, e.tenant_id, e.project_id, e.category_id, e.expense_type, e.description,
	e.amount, e.vat_rate, e.vat_amount, e.tip_amount, e.currency, e.expense_date, e.due_date,
	e.payment_method, COALESCE(e.receipt_number,''), COALESCE(e.vendor,''),
	COALESCE(e.vendor_vat_id,''), COALESCE(e.vendor_iban,''), COALESCE(e.booking_account,''),
	COALESCE(e.entertainment_location,''), COALESCE(e.entertainment_reason,''), COALESCE(e.entertainment_guests,''),
	e.status, COALESCE(e.rejection_reason,''), e.approved_by, e.approved_at, COALESCE(e.notes,''),
	COALESCE(e.cancellation_reason,''), e.cancelled_by, e.cancelled_at, e.paid_date,
	(SELECT COUNT(*) FROM expense_receipts r WHERE r.expense_id = e.id AND r.tenant_id = e.tenant_id AND r.content IS NOT NULL),
	e.recurring_id, e.review_fields, e.created_by, e.created_at, e.updated_at`

type ExpenseRepo struct {
	pool *pgxpool.Pool
}

func NewExpenseRepo(pool *pgxpool.Pool) *ExpenseRepo {
	return &ExpenseRepo{pool: pool}
}

func scanExpense(row pgx.Row) (*domain.Expense, error) {
	e := &domain.Expense{}
	var date time.Time
	var due, paid *time.Time
	err := row.Scan(
		&e.ID, &e.TenantID, &e.ProjectID, &e.CategoryID, &e.ExpenseType, &e.Description,
		&e.Amount, &e.VATRate, &e.VATAmount, &e.TipAmount, &e.Currency, &date, &due,
		&e.PaymentMethod, &e.ReceiptNumber, &e.Vendor,
		&e.VendorVATID, &e.VendorIBAN, &e.BookingAccount,
		&e.EntertainmentLocation, &e.EntertainmentReason, &e.EntertainmentGuests,
		&e.Status, &e.RejectionReason, &e.ApprovedBy, &e.ApprovedAt, &e.Notes,
		&e.CancellationReason, &e.CancelledBy, &e.CancelledAt, &paid,
		&e.ReceiptCount, &e.RecurringID, &e.ReviewFields, &e.CreatedBy, &e.CreatedAt, &e.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	e.NetAmount = e.Amount - e.VATAmount
	e.ExpenseDate = date.Format("2006-01-02")
	if due != nil {
		e.DueDate = due.Format("2006-01-02")
	}
	if paid != nil {
		e.PaidDate = paid.Format("2006-01-02")
	}
	return e, nil
}

func values(e *domain.Expense) []any {
	return []any{
		e.ID, e.TenantID, e.ProjectID, e.CategoryID, e.ExpenseType, e.Description,
		e.Amount, e.VATRate, e.VATAmount, e.TipAmount, e.Currency, e.ExpenseDate, nilIfEmpty(e.DueDate),
		e.PaymentMethod, nilIfEmpty(e.ReceiptNumber), nilIfEmpty(e.Vendor),
		nilIfEmpty(e.VendorVATID), nilIfEmpty(e.VendorIBAN), nilIfEmpty(e.BookingAccount),
		nilIfEmpty(e.EntertainmentLocation), nilIfEmpty(e.EntertainmentReason), nilIfEmpty(e.EntertainmentGuests),
		e.Status, nilIfEmpty(e.RejectionReason), e.ApprovedBy, e.ApprovedAt, nilIfEmpty(e.Notes), nilIfEmpty(e.PaidDate),
	}
}

func (r *ExpenseRepo) Create(ctx context.Context, e *domain.Expense) error {
	return insertExpense(ctx, r.pool, e, nil)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// insertExpense schreibt eine Ausgabe; incomingID verweist auf die E-Rechnung, aus der sie stammt.
func insertExpense(ctx context.Context, db rowQuerier, e *domain.Expense, incomingID *uuid.UUID) error {
	err := db.QueryRow(ctx, `
		INSERT INTO expenses (
			id, tenant_id, project_id, category_id, expense_type, description,
			amount, vat_rate, vat_amount, tip_amount, currency, expense_date, due_date,
			payment_method, receipt_number, vendor, vendor_vat_id, vendor_iban, booking_account,
			entertainment_location, entertainment_reason, entertainment_guests,
			status, rejection_reason, approved_by, approved_at, notes, paid_date, created_by, incoming_invoice_id, recurring_id, review_fields, recurring_date
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,COALESCE($32::text[],'{}'),CASE WHEN $31::uuid IS NULL THEN NULL ELSE $12::date END)
		RETURNING created_at, updated_at`,
		append(values(e), e.CreatedBy, incomingID, e.RecurringID, e.ReviewFields)...,
	).Scan(&e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return fmt.Errorf("expense_repo: create: %w", err)
	}
	return nil
}

func (r *ExpenseRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Expense, error) {
	e, err := scanExpense(r.pool.QueryRow(ctx, `SELECT `+expenseColumns+` FROM expenses e WHERE e.id = $1 AND e.tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("expense_repo: get: %w", err)
	}
	return e, nil
}

// where baut die gemeinsame Bedingung für Liste und Auswertung.
func where(tenantID uuid.UUID, filter domain.ExpenseFilter) (string, []any) {
	conditions, args := []string{"e.tenant_id = $1"}, []any{tenantID}
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, strings.ReplaceAll(condition, "?", fmt.Sprintf("$%d", len(args))))
	}
	if filter.ProjectID != nil {
		add("e.project_id = ?", *filter.ProjectID)
	}
	if filter.CategoryID != nil {
		add("e.category_id = ?", *filter.CategoryID)
	}
	if filter.Status != "" {
		add("e.status = ?", filter.Status)
	}
	if filter.Review {
		conditions = append(conditions, "e.review_fields <> '{}'")
	}
	if filter.From != "" {
		add("e.expense_date >= ?::date", filter.From)
	}
	if filter.To != "" {
		add("e.expense_date <= ?::date", filter.To)
	}
	if query := strings.TrimSpace(filter.Query); query != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
		add("(e.description ILIKE ? OR e.vendor ILIKE ? OR e.receipt_number ILIKE ?)", "%"+escaped+"%")
	}
	return strings.Join(conditions, " AND "), args
}

func (r *ExpenseRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.ExpenseFilter) ([]*domain.Expense, int64, error) {
	condition, args := where(tenantID, filter)
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM expenses e WHERE `+condition, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("expense_repo: count: %w", err)
	}
	page, perPage := max(filter.Page, 1), filter.PerPage
	if perPage < 1 {
		perPage = 20
	}
	query := fmt.Sprintf(`SELECT %s FROM expenses e WHERE %s ORDER BY e.expense_date DESC, e.created_at DESC, e.id LIMIT $%d OFFSET $%d`,
		expenseColumns, condition, len(args)+1, len(args)+2)
	rows, err := r.pool.Query(ctx, query, append(args, perPage, (page-1)*perPage)...)
	if err != nil {
		return nil, 0, fmt.Errorf("expense_repo: list: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.Expense, error) { return scanExpense(row) })
	if err != nil {
		return nil, 0, fmt.Errorf("expense_repo: list: %w", err)
	}
	return items, total, nil
}

const totalsColumns = `COALESCE(SUM(e.amount),0)::bigint, COALESCE(SUM(e.amount - e.vat_amount),0)::bigint, COALESCE(SUM(e.vat_amount),0)::bigint, COUNT(*)`

func (r *ExpenseRepo) Summary(ctx context.Context, tenantID uuid.UUID, filter domain.ExpenseFilter) (*domain.ExpenseSummary, error) {
	condition, args := where(tenantID, filter)
	condition += ` AND e.status NOT IN ('rejected','cancelled')`
	summary := &domain.ExpenseSummary{From: filter.From, To: filter.To}
	rows, err := r.pool.Query(ctx, `SELECT to_char(e.expense_date,'YYYY-MM'), `+totalsColumns+` FROM expenses e WHERE `+condition+` GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		return nil, fmt.Errorf("expense_repo: summary: %w", err)
	}
	summary.Months, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (m domain.MonthTotals, err error) {
		err = row.Scan(&m.Month, &m.Gross, &m.Net, &m.VAT, &m.Count)
		return m, err
	})
	if err != nil {
		return nil, fmt.Errorf("expense_repo: summary: %w", err)
	}
	rows, err = r.pool.Query(ctx, `SELECT e.category_id, COALESCE(c.name,''), `+totalsColumns+`
		FROM expenses e LEFT JOIN expense_categories c ON c.id = e.category_id AND c.tenant_id = e.tenant_id
		WHERE `+condition+` GROUP BY 1, 2 ORDER BY 3 DESC, 2`, args...)
	if err != nil {
		return nil, fmt.Errorf("expense_repo: summary: %w", err)
	}
	summary.Categories, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (c domain.CategoryTotals, err error) {
		err = row.Scan(&c.CategoryID, &c.Name, &c.Gross, &c.Net, &c.VAT, &c.Count)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("expense_repo: summary: %w", err)
	}
	for _, month := range summary.Months {
		summary.Gross += month.Gross
		summary.Net += month.Net
		summary.VAT += month.VAT
		summary.Count += month.Count
	}
	return summary, nil
}

func (r *ExpenseRepo) Update(ctx context.Context, e *domain.Expense, previous string) error {
	err := r.pool.QueryRow(ctx, `
		UPDATE expenses SET
			project_id=$3, category_id=$4, expense_type=$5, description=$6,
			amount=$7, vat_rate=$8, vat_amount=$9, tip_amount=$10, currency=$11, expense_date=$12, due_date=$13,
			payment_method=$14, receipt_number=$15, vendor=$16, vendor_vat_id=$17, vendor_iban=$18, booking_account=$19,
			entertainment_location=$20, entertainment_reason=$21, entertainment_guests=$22,
			status=$23, rejection_reason=$24, approved_by=$25, approved_at=$26, notes=$27,
			paid_date=$28, cancellation_reason=$29, cancelled_by=$30, cancelled_at=$31, review_fields=COALESCE($34::text[],'{}'), updated_at=clock_timestamp()
		WHERE id=$1 AND tenant_id=$2 AND status=$32 AND updated_at=$33
		RETURNING updated_at`, append(values(e), nilIfEmpty(e.CancellationReason), e.CancelledBy, e.CancelledAt, previous, e.UpdatedAt, e.ReviewFields)...).Scan(&e.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Conflict("Der Beleg wurde zwischenzeitlich geändert. Bitte neu laden.")
	}
	if err != nil {
		return fmt.Errorf("expense_repo: update: %w", err)
	}
	return nil
}

func (r *ExpenseRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM expenses WHERE id=$1 AND tenant_id=$2 AND status NOT IN ('approved','cancelled')`, id, tenantID)
	if err != nil {
		return fmt.Errorf("expense_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.Conflict("Der Beleg wurde zwischenzeitlich geändert. Bitte neu laden.")
	}
	return nil
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nilUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
