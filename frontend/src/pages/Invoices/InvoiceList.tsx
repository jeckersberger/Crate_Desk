import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { useAddressFilters } from '../../hooks/useAddressFilters'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { counted, formatMoney } from '../../services/finance'
import { invoicesApi, shownStatus } from '../../services/invoices'
import { usePermissions } from '../../services/roles'
import { INVOICE_STATUS_LABELS, INVOICE_TYPE_LABELS, type Invoice } from '../../types/invoice'
import { DatevDialog } from './DatevDialog'
import { FinancePage, InvoiceBadge, invoiceTitle, Loaded, Pager, showDay, Stats } from './financeViews'

const PER_PAGE = 25

export function InvoiceTable({ invoices }: { invoices: Invoice[] }) {
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Rechnung</th><th>Kunde</th><th>Datum</th><th>Fällig</th><th>Status</th><th className="is-number">Gesamt</th><th className="is-number">Bezahlt</th></tr></thead>
        <tbody>
          {invoices.map(invoice => (
            <tr key={invoice.id}>
              <td><Link to={`/invoices/${invoice.id}`}>{invoiceTitle(invoice)}</Link>{invoice.invoice_type !== 'invoice' && <small>{INVOICE_TYPE_LABELS[invoice.invoice_type]}</small>}</td>
              <td>{invoice.customer_name}</td>
              <td>{showDay(invoice.invoice_date)}</td>
              <td>{showDay(invoice.due_date)}</td>
              <td><InvoiceBadge status={shownStatus(invoice)} /></td>
              <td className="is-number">{formatMoney(invoice.total_gross)}</td>
              <td className="is-number">{formatMoney(invoice.amount_paid)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function InvoiceList() {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const [params, change, setParams] = useAddressFilters()
  const [exporting, setExporting] = useState(false)
  const filter = { status: params.get('status') || undefined, q: params.get('q') || undefined, from: params.get('from') || undefined, to: params.get('to') || undefined }
  const page = Math.max(1, Number(params.get('page')) || 1)
  const [term, setTerm] = useState(filter.q ?? '')
  useEffect(() => {
    if (term.trim() === (params.get('q') ?? '')) return
    const timer = setTimeout(() => change({ q: term.trim() }), 300)
    return () => clearTimeout(timer)
  })
  const stats = useQuery({ queryKey: ['finance', 'invoice-stats'], queryFn: () => invoicesApi.stats() })
  const invoices = useQuery({ queryKey: ['finance', 'invoices', filter, page], queryFn: () => invoicesApi.list(filter, page, PER_PAGE), placeholderData: keepPreviousData })
  const filtered = Object.values(filter).some(Boolean)

  return (
    <FinancePage title="Rechnungen" hint="Rechnungen schreiben, abschließen, versenden und Zahlungen erfassen" actions={<>
      {manage && <button type="button" className="btn btn--secondary" onClick={() => setExporting(true)}>DATEV-Export</button>}
      {manage && <button type="button" className="btn btn--primary" onClick={() => navigate('/invoices/new')}>+ Neue Rechnung</button>}
    </>}>
      <Loaded query={stats} failed="Übersicht konnte nicht geladen werden">
        {data => <Stats label="Übersicht" cards={[
          ['Offen', formatMoney(data.open_amount), counted(data.open_count, 'Rechnung', 'Rechnungen')], ['Überfällig', formatMoney(data.overdue_amount), counted(data.overdue_count, 'Rechnung', 'Rechnungen')],
          ['Berechnet dieses Jahr', formatMoney(data.invoiced_gross), `${formatMoney(data.invoiced_net)} netto`], ['Eingegangen dieses Jahr', formatMoney(data.received), 'erfasste Zahlungen'],
        ]} />}
      </Loaded>
      <div className="module-filters">
        <Input id="invoice-search" type="search" label="Suche" placeholder="Nummer oder Kunde" maxLength={200} value={term} onChange={event => setTerm(event.target.value)} />
        <Select id="invoice-status" label="Status" value={filter.status ?? ''} onChange={event => change({ status: event.target.value })}
          options={[{ value: '', label: 'Alle' }, { value: 'open', label: 'Alle offenen' }, ...Object.entries(INVOICE_STATUS_LABELS).map(([value, label]) => ({ value, label }))]} />
        <Input id="invoice-from" type="date" label="Rechnungsdatum von" value={filter.from ?? ''} onChange={event => change({ from: event.target.value })} />
        <Input id="invoice-to" type="date" label="Rechnungsdatum bis" value={filter.to ?? ''} onChange={event => change({ to: event.target.value })} />
      </div>
      <Loaded query={invoices} failed="Rechnungen konnten nicht geladen werden">
        {data => data.items.length === 0
          ? filtered ? <EmptyState title="Keine passenden Rechnungen" description="Bitte Suche oder Filter ändern." actionLabel="Filter zurücksetzen" onAction={() => { setTerm(''); setParams({}) }} />
            : <EmptyState title="Noch keine Rechnungen" description="Rechnungen entstehen direkt, aus einem Projekt oder aus einem angenommenen Angebot." actionLabel={manage ? 'Erste Rechnung schreiben' : undefined} onAction={() => navigate('/invoices/new')} />
          : <><InvoiceTable invoices={data.items} /><Pager page={page} perPage={PER_PAGE} total={data.total} onChange={next => change({ page: String(next) })} /></>}
      </Loaded>
      {exporting && <DatevDialog onClose={() => setExporting(false)} />}
    </FinancePage>
  )
}

export default InvoiceList
