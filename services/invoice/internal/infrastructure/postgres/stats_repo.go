package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Stats summiert Umsatz (nach Rechnungsdatum), Zahlungseingänge (nach
// Zahlungsdatum) und den heutigen Stand offener Forderungen.
func (r *InvoiceRepo) Stats(ctx context.Context, tenantID uuid.UUID, f domain.StatsFilter) (*domain.InvoiceStats, error) {
	stats := &domain.InvoiceStats{From: f.From, To: f.To, Months: []domain.InvoiceMonth{}}
	err := r.db.QueryRow(ctx, `SELECT COALESCE(SUM(total_gross-amount_paid-amount_credited-amount_discounted),0), COUNT(*),
			COALESCE(SUM(total_gross-amount_paid-amount_credited-amount_discounted) FILTER (WHERE due_date < $4::date),0), COUNT(*) FILTER (WHERE due_date < $4::date)
		FROM invoices WHERE tenant_id=$1 AND invoice_type=ANY($2) AND status=ANY($3) AND total_gross>amount_paid+amount_credited+amount_discounted
			AND ($5::uuid IS NULL OR project_id=$5)`,
		tenantID, domain.PayableTypes, domain.OpenStatuses, f.Today, f.ProjectID,
	).Scan(&stats.OpenAmount, &stats.OpenCount, &stats.OverdueAmount, &stats.OverdueCount)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `
		WITH invoiced AS (
			SELECT to_char(i.invoice_date,'YYYY-MM') AS month,
			       SUM(CASE WHEN b.type='credit_note' THEN -i.total_net ELSE i.total_net END) AS net,
			       SUM(CASE WHEN b.type='credit_note' THEN -i.total_vat ELSE i.total_vat END) AS vat,
			       SUM(CASE WHEN b.type='credit_note' THEN -i.total_gross ELSE i.total_gross END) AS gross
			  FROM invoices i
			  LEFT JOIN invoices o ON i.invoice_type='reversal' AND o.id=i.original_invoice_id AND o.tenant_id=i.tenant_id
			 -- Ein Storno zählt wie sein Ursprungsbeleg, nur mit umgekehrtem Vorzeichen.
			 CROSS JOIN LATERAL (SELECT COALESCE(o.invoice_type, i.invoice_type) AS type) b
			 WHERE i.tenant_id=$1 AND i.status<>'draft' AND b.type<>'proforma'
			   AND i.invoice_date BETWEEN $2::date AND $3::date AND ($4::uuid IS NULL OR i.project_id=$4)
			 GROUP BY 1),
		received AS (
			SELECT to_char(p.payment_date,'YYYY-MM') AS month, SUM(p.amount) AS amount, SUM(p.discount-p.discount_vat) AS discount_net, SUM(p.discount_vat) AS discount_vat
			  FROM payments p JOIN invoices i ON i.id=p.invoice_id AND i.tenant_id=p.tenant_id
			 WHERE p.tenant_id=$1 AND p.payment_date BETWEEN $2::date AND $3::date AND ($4::uuid IS NULL OR i.project_id=$4)
			 GROUP BY 1)
		SELECT to_char(m,'YYYY-MM'), COALESCE(i.net,0)::bigint, COALESCE(i.vat,0)::bigint, COALESCE(i.gross,0)::bigint, COALESCE(r.amount,0)::bigint,
		       COALESCE(r.discount_net,0)::bigint, COALESCE(r.discount_vat,0)::bigint
		  FROM generate_series(date_trunc('month',$2::date::timestamp), $3::date::timestamp, interval '1 month') m
		  LEFT JOIN invoiced i ON i.month=to_char(m,'YYYY-MM')
		  LEFT JOIN received r ON r.month=to_char(m,'YYYY-MM')
		 ORDER BY 1`, tenantID, f.From, f.To, f.ProjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		month := domain.InvoiceMonth{}
		if err := rows.Scan(&month.Month, &month.Net, &month.Vat, &month.Gross, &month.Received, &month.DiscountNet, &month.DiscountVat); err != nil {
			return nil, err
		}
		stats.InvoicedNet += month.Net
		stats.InvoicedVat += month.Vat
		stats.InvoicedGross += month.Gross
		stats.Received += month.Received
		stats.DiscountNet += month.DiscountNet
		stats.DiscountVat += month.DiscountVat
		stats.Months = append(stats.Months, month)
	}
	return stats, rows.Err()
}
