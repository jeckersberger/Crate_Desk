import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { useAddressFilters } from '../../hooks/useAddressFilters'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { depositsApi } from '../../services/deposits'
import { counted, formatMoney } from '../../services/finance'
import { DEPOSIT_STATUS_LABELS, type Deposit, type DepositFilter } from '../../types/deposit'
import { FinancePage, Loaded, Pager, Stats } from '../Invoices/financeViews'
import { DepositBadge } from './DepositBadge'

const PER_PAGE = 25
const STATES: Record<string, string> = { active: 'Noch nicht abgeschlossen', ...DEPOSIT_STATUS_LABELS }

function DepositTable({ deposits }: { deposits: Deposit[] }) {
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Projekt</th><th>Kunde</th><th>Status</th><th className="is-number">Vereinbart</th><th className="is-number">Erhalten</th><th className="is-number">Verwahrt</th></tr></thead>
        <tbody>{deposits.map(deposit => <tr key={deposit.id}>
          <td><Link to={`/projects/${deposit.project_id}?tab=finance`}>{deposit.project_name || 'Projekt'}</Link></td>
          <td>{deposit.customer_name}</td>
          <td><DepositBadge status={deposit.status} /></td>
          <td className="is-number">{formatMoney(deposit.amount)}</td>
          <td className="is-number">{formatMoney(deposit.received)}</td>
          <td className="is-number">{formatMoney(deposit.held)}</td>
        </tr>)}</tbody>
      </table>
    </div>
  )
}

function DepositsPage() {
  const [params, change, setParams] = useAddressFilters()
  const state = params.get('state') ?? 'active', q = params.get('q') ?? '', page = Math.max(1, Number(params.get('page')) || 1)
  const [term, setTerm] = useState(q)
  // 'all' steht in der Adresse, weil ohne Angabe nur offene Kautionen erscheinen.
  const filter: DepositFilter = { state: state in STATES ? state as DepositFilter['state'] : undefined, q: q || undefined }
  useEffect(() => {
    if (term.trim() === q) return
    const timer = setTimeout(() => change({ q: term.trim() }), 300)
    return () => clearTimeout(timer)
  })
  const summary = useQuery({ queryKey: ['finance', 'deposit-summary'], queryFn: depositsApi.summary })
  const deposits = useQuery({ queryKey: ['finance', 'deposits', filter, page], queryFn: () => depositsApi.list(filter, page, PER_PAGE), placeholderData: keepPreviousData })
  return (
    <FinancePage title="Kautionen" hint="Welche Kautionen noch fehlen und welches Geld Sie gerade für Kunden verwahren">
      <Loaded query={summary} failed="Übersicht konnte nicht geladen werden">
        {data => <Stats label="Übersicht" cards={[['Verwahrt', formatMoney(data.held), counted(data.held_count, 'Kaution', 'Kautionen')], ['Noch erwartet', formatMoney(data.expected), counted(data.expected_count, 'Kaution', 'Kautionen')]]} />}
      </Loaded>
      <div className="module-filters">
        <Input id="deposit-search" type="search" label="Suche" placeholder="Projekt oder Kunde" maxLength={200} value={term} onChange={event => setTerm(event.target.value)} />
        <Select id="deposit-state" label="Status" value={state} onChange={event => change({ state: event.target.value === 'active' ? '' : event.target.value })}
          options={[...Object.entries(STATES).map(([value, label]) => ({ value, label })), { value: 'all', label: 'Alle' }]} />
      </div>
      <Loaded query={deposits} failed="Kautionen konnten nicht geladen werden">
        {data => data.items.length === 0
          ? q || state !== 'active' ? <EmptyState title="Keine passenden Kautionen" description="Bitte Suche oder Filter ändern." actionLabel="Filter zurücksetzen" onAction={() => { setTerm(''); setParams({}) }} />
            : <EmptyState title="Keine offenen Kautionen" description="Eine Kaution vereinbaren Sie im Projekt unter Finanzen. Steht sie schon im Angebot, wird der Betrag dort vorgeschlagen." />
          : <><DepositTable deposits={data.items} /><Pager page={page} perPage={PER_PAGE} total={data.total} onChange={next => change({ page: String(next) })} /></>}
      </Loaded>
    </FinancePage>
  )
}

export default DepositsPage
