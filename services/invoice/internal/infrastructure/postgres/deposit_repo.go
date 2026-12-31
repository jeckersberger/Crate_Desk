package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// DepositRepo speichert Kautionen und ihre Bewegungen.
type DepositRepo struct{ db database.DBTX }

const depositFrom = ` FROM deposits d LEFT JOIN LATERAL (SELECT
	COALESCE(SUM(m.amount) FILTER (WHERE m.kind='received'),0)::bigint AS received, COALESCE(SUM(m.amount) FILTER (WHERE m.kind='returned'),0)::bigint AS returned,
	COALESCE(SUM(m.amount) FILTER (WHERE m.kind='retained'),0)::bigint AS retained, COALESCE(SUM(m.amount) FILTER (WHERE m.kind='offset'),0)::bigint AS offset_sum,
	COALESCE(SUM(CASE WHEN m.kind='received' THEN m.amount ELSE -m.amount END),0)::bigint AS held
	FROM deposit_movements m WHERE m.deposit_id=d.id AND m.tenant_id=d.tenant_id) s ON TRUE`

const depositSelect = `SELECT d.id, d.tenant_id, d.project_id, d.project_name, d.customer_id, d.customer_name, d.customer_address, d.language, d.amount, d.note, d.created_by, d.created_at,
	s.received, s.returned, s.retained, s.offset_sum` + depositFrom

// depositStates bildet domain.Deposit.Settle in SQL ab.
var depositStates = map[string]string{
	"active":              "(s.received=0 OR s.held>0)",
	domain.DepositOpen:    "s.received=0",
	domain.DepositPartial: "s.held>0 AND s.received>0 AND s.received<d.amount",
	domain.DepositHeld:    "s.held>0 AND s.received>=d.amount",
	domain.DepositSettled: "s.received>0 AND s.held<=0",
}

func scanDeposit(row pgx.Row) (*domain.Deposit, error) {
	d := &domain.Deposit{Movements: []*domain.DepositMovement{}}
	if err := row.Scan(&d.ID, &d.TenantID, &d.ProjectID, &d.ProjectName, &d.CustomerID, &d.CustomerName, &d.CustomerAddress, &d.Language, &d.Amount, &d.Note, &d.CreatedBy, &d.CreatedAt,
		&d.Received, &d.Returned, &d.Retained, &d.Offset); err != nil {
		return nil, translate(err)
	}
	d.Settle()
	return d, nil
}

func (r *DepositRepo) Create(ctx context.Context, d *domain.Deposit) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO deposits (id, tenant_id, project_id, project_name, customer_id, customer_name, customer_address, language, amount, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING created_at`,
		d.ID, d.TenantID, d.ProjectID, d.ProjectName, d.CustomerID, d.CustomerName, d.CustomerAddress, d.Language, d.Amount, d.Note, d.CreatedBy).Scan(&d.CreatedAt))
}

func (r *DepositRepo) Get(ctx context.Context, id, tenantID uuid.UUID) (*domain.Deposit, error) {
	d, err := scanDeposit(r.db.QueryRow(ctx, depositSelect+` WHERE d.id=$1 AND d.tenant_id=$2`, id, tenantID))
	if err != nil {
		return nil, err
	}
	return d, r.attach(ctx, tenantID, []*domain.Deposit{d})
}

// Lock sperrt zuerst und liest danach: So zählen auch Bewegungen, auf deren Buchung die Sperre gewartet hat.
func (r *DepositRepo) Lock(ctx context.Context, id, tenantID uuid.UUID) (*domain.Deposit, error) {
	if err := exec(ctx, r.db, `SELECT 1 FROM deposits WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenantID); err != nil {
		return nil, err
	}
	return r.Get(ctx, id, tenantID)
}

func (r *DepositRepo) attach(ctx context.Context, tenantID uuid.UUID, deposits []*domain.Deposit) error {
	if len(deposits) == 0 {
		return nil
	}
	ids, byID := make([]uuid.UUID, len(deposits)), map[uuid.UUID]*domain.Deposit{}
	for i, d := range deposits {
		ids[i], byID[d.ID] = d.ID, d
	}
	rows, err := r.db.Query(ctx, `SELECT m.id, m.tenant_id, m.deposit_id, m.kind, m.amount, to_char(m.movement_date,'YYYY-MM-DD'), m.method, m.reason, m.invoice_id, COALESCE(i.invoice_number,''),
			m.payment_id, m.reverses_movement_id, EXISTS (SELECT 1 FROM deposit_movements o WHERE o.reverses_movement_id=m.id), m.created_by, m.created_at
		FROM deposit_movements m LEFT JOIN invoices i ON i.id=m.invoice_id AND i.tenant_id=m.tenant_id
		WHERE m.tenant_id=$1 AND m.deposit_id=ANY($2) ORDER BY m.created_at, m.id`, tenantID, ids)
	movements, err := collect(rows, err, func(row pgx.Row) (*domain.DepositMovement, error) {
		m := &domain.DepositMovement{}
		err := row.Scan(&m.ID, &m.TenantID, &m.DepositID, &m.Kind, &m.Amount, &m.Date, &m.Method, &m.Reason, &m.InvoiceID, &m.InvoiceNumber, &m.PaymentID, &m.ReversesMovementID, &m.Reversed, &m.CreatedBy, &m.CreatedAt)
		return m, translate(err)
	})
	for _, m := range movements {
		byID[m.DepositID].Movements = append(byID[m.DepositID].Movements, m)
	}
	return err
}

func (r *DepositRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.DepositFilter) ([]*domain.Deposit, int64, error) {
	where, args := "d.tenant_id=$1", []any{tenantID}
	add := func(condition string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(condition, "?", fmt.Sprintf("$%d", len(args)))
	}
	if condition := depositStates[filter.State]; condition != "" {
		where += " AND " + condition
	}
	if filter.ProjectID != nil {
		add("d.project_id=?", *filter.ProjectID)
	}
	if filter.CustomerID != nil {
		add("d.customer_id=?", *filter.CustomerID)
	}
	if filter.Query != "" {
		add("(d.customer_name ILIKE ? OR d.project_name ILIKE ?)", "%"+likeEscaper.Replace(filter.Query)+"%")
	}
	var total int64
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*)`+depositFrom+` WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	limit, offset := pageBounds(filter.Page, filter.PerPage)
	rows, err := r.db.Query(ctx, fmt.Sprintf(`%s WHERE %s ORDER BY d.created_at DESC, d.id LIMIT %d OFFSET %d`, depositSelect, where, limit, offset), args...)
	deposits, err := collect(rows, err, scanDeposit)
	if err != nil {
		return nil, 0, err
	}
	return deposits, total, r.attach(ctx, tenantID, deposits)
}

func (r *DepositRepo) Update(ctx context.Context, d *domain.Deposit) error {
	return exec(ctx, r.db, `UPDATE deposits SET amount=$3, note=$4, updated_at=NOW() WHERE id=$1 AND tenant_id=$2`, d.ID, d.TenantID, d.Amount, d.Note)
}

func (r *DepositRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	return exec(ctx, r.db, `DELETE FROM deposits WHERE id=$1 AND tenant_id=$2`, id, tenantID)
}

func (r *DepositRepo) AddMovement(ctx context.Context, m *domain.DepositMovement) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO deposit_movements (id, tenant_id, deposit_id, kind, amount, movement_date, method, reason, invoice_id, payment_id, reverses_movement_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6::date,$7,$8,$9,$10,$11,$12) RETURNING created_at`,
		m.ID, m.TenantID, m.DepositID, m.Kind, m.Amount, m.Date, m.Method, m.Reason, m.InvoiceID, m.PaymentID, m.ReversesMovementID, m.CreatedBy).Scan(&m.CreatedAt))
}

func (r *DepositRepo) Retained(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.RetainedDeposit, error) {
	rows, err := r.db.Query(ctx, `SELECT to_char(m.movement_date,'YYYY-MM-DD'), m.amount, d.customer_name, d.project_name, m.reason
		FROM deposit_movements m JOIN deposits d ON d.id=m.deposit_id AND d.tenant_id=m.tenant_id
		WHERE m.tenant_id=$1 AND m.kind='retained' AND m.movement_date BETWEEN $2::date AND $3::date ORDER BY m.movement_date, m.created_at`, tenantID, from, to)
	return collect(rows, err, func(row pgx.Row) (*domain.RetainedDeposit, error) {
		d := &domain.RetainedDeposit{}
		return d, row.Scan(&d.Date, &d.Amount, &d.CustomerName, &d.ProjectName, &d.Reason)
	})
}

func (r *DepositRepo) Summary(ctx context.Context, tenantID uuid.UUID) (*domain.DepositSummary, error) {
	s := &domain.DepositSummary{}
	return s, translate(r.db.QueryRow(ctx, `SELECT COALESCE(SUM(s.held) FILTER (WHERE s.held>0),0)::bigint, COUNT(*) FILTER (WHERE s.held>0),
			COALESCE(SUM(d.amount-s.received) FILTER (WHERE s.received<d.amount AND (s.received=0 OR s.held>0)),0)::bigint,
			COUNT(*) FILTER (WHERE s.received<d.amount AND (s.received=0 OR s.held>0))`+depositFrom+` WHERE d.tenant_id=$1`, tenantID).
		Scan(&s.Held, &s.HeldCount, &s.Expected, &s.ExpectedCount))
}

func (r *DepositRepo) Receipt(ctx context.Context, movementID, tenantID uuid.UUID) (*domain.DepositReceipt, error) {
	receipt := &domain.DepositReceipt{MovementID: movementID, TenantID: tenantID}
	return optional(receipt, r.db.QueryRow(ctx, `SELECT number, pdf FROM deposit_receipts WHERE movement_id=$1 AND tenant_id=$2`, movementID, tenantID).Scan(&receipt.Number, &receipt.PDF))
}

func (r *DepositRepo) SaveReceipt(ctx context.Context, receipt *domain.DepositReceipt) error {
	return exec(ctx, r.db, `INSERT INTO deposit_receipts (movement_id, tenant_id, number, pdf) VALUES ($1,$2,$3,$4)`, receipt.MovementID, receipt.TenantID, receipt.Number, receipt.PDF)
}
