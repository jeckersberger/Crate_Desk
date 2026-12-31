import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { formatMoney } from '../../services/finance'
import { quotesApi } from '../../services/invoices'
import { usePermissions } from '../../services/roles'
import { QUOTE_STATUS_LABELS, type Quote } from '../../types/invoice'
import { FinancePage, Loaded, Pager, QuoteBadge, showDay } from '../Invoices/financeViews'

const PER_PAGE = 25

export function QuoteTable({ quotes }: { quotes: Quote[] }) {
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Angebot</th><th>Kunde</th><th>Datum</th><th>Gültig bis</th><th>Status</th><th className="is-number">Gesamt</th></tr></thead>
        <tbody>
          {quotes.map(quote => (
            <tr key={quote.id}>
              <td><Link to={`/quotes/${quote.id}`}>{quote.quote_number}</Link>{quote.subject && <small>{quote.subject}</small>}</td>
              <td>{quote.customer_name}</td>
              <td>{showDay(quote.quote_date)}</td>
              <td>{showDay(quote.valid_until)}</td>
              <td><QuoteBadge status={quote.status} />{quote.converted_invoice_id && <small>In Rechnung umgewandelt</small>}</td>
              <td className="is-number">{formatMoney(quote.total_gross)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function QuotesPage() {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const [term, setTerm] = useState(''), [search, setSearch] = useState(''), [status, setStatus] = useState(''), [page, setPage] = useState(1)
  useEffect(() => {
    const timer = setTimeout(() => { setSearch(term.trim()); setPage(1) }, 300)
    return () => clearTimeout(timer)
  }, [term])
  const quotes = useQuery({ queryKey: ['finance', 'quotes', search, status, page], queryFn: () => quotesApi.list({ q: search || undefined, status: status || undefined }, page, PER_PAGE), placeholderData: keepPreviousData })
  return (
    <FinancePage title="Angebote" hint="Angebote schreiben, dem Kunden als Link schicken und in Rechnungen umwandeln" actions={manage && <button type="button" className="btn btn--primary" onClick={() => navigate('/quotes/new')}>+ Neues Angebot</button>}>
      <div className="module-filters">
        <Input id="quote-search" type="search" label="Suche" placeholder="Nummer, Kunde oder Betreff" maxLength={200} value={term} onChange={event => setTerm(event.target.value)} />
        <Select id="quote-status" label="Status" value={status} options={[{ value: '', label: 'Alle' }, ...Object.entries(QUOTE_STATUS_LABELS).map(([value, label]) => ({ value, label }))]} onChange={event => { setStatus(event.target.value); setPage(1) }} />
      </div>
      <Loaded query={quotes} failed="Angebote konnten nicht geladen werden">
        {data => data.items.length === 0
          ? search || status ? <EmptyState title="Keine passenden Angebote" description="Bitte Suche oder Filter ändern." actionLabel="Filter zurücksetzen" onAction={() => { setTerm(''); setStatus('') }} />
            : <EmptyState title="Noch keine Angebote" description="Erstellen Sie ein Angebot direkt oder aus einem Projekt." actionLabel={manage ? 'Erstes Angebot schreiben' : undefined} onAction={() => navigate('/quotes/new')} />
          : <><QuoteTable quotes={data.items} /><Pager page={page} perPage={PER_PAGE} total={data.total} onChange={setPage} /></>}
      </Loaded>
    </FinancePage>
  )
}

export default QuotesPage
