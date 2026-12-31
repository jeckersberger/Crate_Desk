import { PAYMENT_MEANS_LABELS, TAX_EXEMPTION_LABELS } from '../../services/eInvoice'
import { invoicesApi } from '../../services/invoices'
import { E_INVOICE_FORMAT_LABELS, type Invoice } from '../../types/invoice'
import { Card, Fact, Loaded } from './financeViews'
import { useMissingDetails } from './InvoiceReadiness'
import { useDownload } from './useFinanceAction'

/** Entwürfe nennen fehlende Pflichtangaben, abgeschlossene Rechnungen bieten die gespeicherte XML-Datei an. */
export function EInvoiceSection({ invoice, manage }: { invoice: Invoice; manage: boolean }) {
  const draft = invoice.status === 'draft', chosen = invoice.e_invoice_format !== ''
  const check = useMissingDetails(invoice)
  const download = useDownload('E-Rechnung konnte nicht geladen werden')
  const facts: [string, string][] = [
    ['Leitweg-ID', invoice.leitweg_id], ['Kundenreferenz', invoice.customer_reference], ['Bestellnummer', invoice.purchase_order_number],
    ['Elektronische Adresse', invoice.customer_electronic_address], ['Zahlungsart', PAYMENT_MEANS_LABELS[invoice.payment_means_code] ?? ''], ['0 % Umsatzsteuer', TAX_EXEMPTION_LABELS[invoice.tax_exemption_category] ?? ''],
  ]
  return (
    <Card title="E-Rechnung" actions={chosen && !draft && <button type="button" className="btn btn--secondary btn--sm" disabled={download.isPending} onClick={() => download.mutate({ load: () => invoicesApi.xml(invoice.id), name: `${invoice.invoice_number}.xml` })}>XML herunterladen</button>}>
      <dl className="module-facts">
        <Fact label="Format">{E_INVOICE_FORMAT_LABELS[invoice.e_invoice_format]}</Fact>
        {chosen && facts.filter(([, value]) => value).map(([label, value]) => <Fact key={label} label={label}>{value}</Fact>)}
      </dl>
      {draft && chosen && manage && (
        <Loaded query={check} failed="Pflichtangaben konnten nicht geprüft werden">
          {({ missing }) => missing.length === 0 ? <p className="module-hint" role="status">Alle Pflichtangaben sind vorhanden.</p> : <p className="module-hint">{missing.length === 1 ? 'Eine Pflichtangabe fehlt' : `${missing.length} Pflichtangaben fehlen`} noch, siehe oben.</p>}
        </Loaded>
      )}
    </Card>
  )
}
