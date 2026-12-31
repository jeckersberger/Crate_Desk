package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// ReportRepo wertet abgeschlossene Belege aus.
type ReportRepo struct{ db database.DBTX }

// signedInvoices rechnet wie Stats: Ein Storno zählt wie sein Ursprungsbeleg mit
// umgekehrtem Vorzeichen, Gutschriften mindern, Proforma-Rechnungen zählen nicht.
// Teilrechnungen sind eigene Belege, ihr Ausgangsentwurf bleibt ein Entwurf.
const signedInvoices = `signed AS (
	SELECT i.id, i.customer_id, i.customer_name, i.project_id, i.invoice_date, i.discount_pct, i.created_at,
	       CASE WHEN COALESCE(o.invoice_type,i.invoice_type)='credit_note' THEN -1 ELSE 1 END AS sign, i.total_net, i.deductions, i.invoice_type='reversal' AS reversal
	  FROM invoices i
	  LEFT JOIN invoices o ON i.invoice_type='reversal' AND o.id=i.original_invoice_id AND o.tenant_id=i.tenant_id
	 WHERE i.tenant_id=$1 AND i.status<>'draft' AND COALESCE(o.invoice_type,i.invoice_type)<>'proforma')`

func (r *ReportRepo) ByCustomer(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.CustomerRevenue, error) {
	rows, err := r.db.Query(ctx, `WITH `+signedInvoices+`, entries AS (
			SELECT customer_id, customer_name, created_at, sign*total_net AS net, 0::bigint AS received, 0::bigint AS open
			  FROM signed WHERE invoice_date BETWEEN $2::date AND $3::date
			UNION ALL
			SELECT i.customer_id, i.customer_name, i.created_at, 0, p.amount, 0
			  FROM payments p JOIN invoices i ON i.id=p.invoice_id AND i.tenant_id=p.tenant_id
			 WHERE p.tenant_id=$1 AND p.payment_date BETWEEN $2::date AND $3::date
			UNION ALL
			SELECT customer_id, customer_name, created_at, 0, 0, total_gross-amount_paid-amount_credited-amount_discounted
			  FROM invoices WHERE tenant_id=$1 AND invoice_type=ANY($4) AND status=ANY($5) AND total_gross>amount_paid+amount_credited+amount_discounted)
		SELECT customer_id, (array_agg(btrim(customer_name) ORDER BY created_at DESC))[1], SUM(net)::bigint, SUM(received)::bigint, SUM(open)::bigint
		  FROM entries GROUP BY customer_id, CASE WHEN customer_id IS NULL THEN lower(btrim(customer_name)) END
		 ORDER BY 3 DESC, 2`, tenantID, from, to, domain.PayableTypes, domain.OpenStatuses)
	return collect(rows, err, func(row pgx.Row) (*domain.CustomerRevenue, error) {
		c := &domain.CustomerRevenue{}
		return c, row.Scan(&c.CustomerID, &c.CustomerName, &c.InvoicedNet, &c.Received, &c.Open)
	})
}

func (r *ReportRepo) ByProject(ctx context.Context, tenantID uuid.UUID) ([]*domain.ProjectBilling, error) {
	rows, err := r.db.Query(ctx, `WITH `+signedInvoices+`, sums AS (
			SELECT project_id, SUM(sign*total_net)::bigint AS net FROM signed WHERE project_id IS NOT NULL GROUP BY 1
		), shares AS (
			SELECT project_id, original_invoice_id, SUM(partial_percentage) AS percentage FROM invoices
			 WHERE tenant_id=$1 AND project_id IS NOT NULL AND invoice_type='partial' AND status NOT IN ('draft','cancelled') GROUP BY 1,2
		), documents AS (
			SELECT i.project_id, bool_or(i.invoice_type IN ('invoice','final') AND i.status NOT IN ('draft','cancelled')) AS final,
			       -- Der Ausgangsentwurf von Teil- und Schlussrechnungen ist selbst kein offener Beleg.
			       COUNT(*) FILTER (WHERE i.status='draft' AND i.invoice_type<>'proforma' AND NOT EXISTS (
			           SELECT 1 FROM invoices p WHERE p.tenant_id=i.tenant_id AND p.original_invoice_id=i.id AND p.invoice_type IN ('partial','final') AND p.status<>'cancelled')) AS drafts
			  FROM invoices i WHERE i.tenant_id=$1 AND i.project_id IS NOT NULL GROUP BY 1)
		SELECT d.project_id, d.final OR EXISTS (SELECT 1 FROM shares s WHERE s.project_id=d.project_id AND s.percentage>=100), COALESCE(s.net,0), d.drafts
		  FROM documents d LEFT JOIN sums s USING (project_id) ORDER BY 1`, tenantID)
	return collect(rows, err, func(row pgx.Row) (*domain.ProjectBilling, error) {
		p := &domain.ProjectBilling{}
		return p, row.Scan(&p.ProjectID, &p.Billed, &p.InvoicedNet, &p.OpenDocuments)
	})
}

// ByEquipment rechnet den Umsatz der Positionen zusammen, die zu einem Gerät gehören.
func (r *ReportRepo) ByEquipment(ctx context.Context, tenantID uuid.UUID, from, to string) (*domain.EquipmentRevenueReport, error) {
	report := &domain.EquipmentRevenueReport{}
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM invoice_items it WHERE it.tenant_id=$1 AND it.equipment_id IS NOT NULL)`, tenantID).Scan(&report.Linked)
	if err != nil {
		return nil, translate(err)
	}
	if !report.Linked {
		report.Rows = []*domain.EquipmentRevenue{}
		return report, nil
	}
	rows, err := r.db.Query(ctx, `WITH `+signedInvoices+`, counted AS (
			SELECT id, sign, discount_pct FROM signed WHERE invoice_date BETWEEN $2::date AND $3::date
			UNION ALL
			-- Eine Schlussrechnung listet die volle Leistung. Was die abgezogenen Belege je Gerät schon
			-- berechnet haben, zählt dort bereits; ein Storno der Schlussrechnung gibt es wieder frei.
			SELECT p.id, CASE WHEN s.reversal THEN 1 ELSE -1 END * CASE WHEN p.invoice_type='credit_note' THEN -1 ELSE 1 END, p.discount_pct
			  FROM signed s CROSS JOIN LATERAL jsonb_array_elements(COALESCE(s.deductions,'[]')) d
			  JOIN invoices p ON p.id=(d->>'invoice_id')::uuid AND p.tenant_id=$1
			 WHERE s.invoice_date BETWEEN $2::date AND $3::date)
		SELECT it.equipment_id,
		       SUM(s.sign*round(round(it.quantity::numeric*it.unit_price*(10000-it.discount_pct)/10000)*(10000-s.discount_pct)/10000))::bigint
		  FROM counted s JOIN invoice_items it ON it.invoice_id=s.id AND it.tenant_id=$1
		 WHERE it.equipment_id IS NOT NULL
		 GROUP BY 1 ORDER BY 1`, tenantID, from, to)
	report.Rows, err = collect(rows, err, func(row pgx.Row) (*domain.EquipmentRevenue, error) {
		e := &domain.EquipmentRevenue{}
		return e, row.Scan(&e.EquipmentID, &e.InvoicedNet)
	})
	return report, err
}

var _ domain.ReportRepository = (*ReportRepo)(nil)
