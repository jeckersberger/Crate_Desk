import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Handshake, PackagePlus } from 'lucide-react'
import EmptyState from '../../../components/EmptyState/EmptyState'
import ErrorState from '../../../components/ErrorState/ErrorState'
import { Input } from '../../../components/Form/Input'
import { Select } from '../../../components/Form/Select'
import { SkeletonTable } from '../../../components/Skeleton/SkeletonLoader'
import { FINISHED_PAGE, loanKeys, loanService } from '../../../services/loans'
import { wireError } from '../../../services/moduleWire'
import { usePermissions } from '../../../services/roles'
import type { LoanEntry, LoanRole } from '../../../types/loan'
import { Pager } from '../../Invoices/financeViews'
import { SubRentalDetail } from '../SubRentalDetail'
import { SubRentalForm } from '../SubRentalForm'
import { LoanDetail } from './LoanDetail'
import { LoanTable } from './LoanTable'
import { isLate, isOut } from './loanText'
import { PartnerSearch } from './PartnerSearch'
import { StaffRequest } from './StaffRequest'
import './loans.scss'

const REFRESH = 20_000

const views = {
  borrower: { failed: 'Zumietungen konnten nicht geladen werden', none: 'Noch keine Zumietungen', hint: 'Hier verfolgen Sie Material und Personal, das Sie von Partnerfirmen bekommen.', icon: PackagePlus, noMatch: 'Keine Zumietung passt zu Suche und Status.' },
  lender: { failed: 'Anfragen konnten nicht geladen werden', none: 'Noch keine Anfragen von Partnern', hint: 'Verbundene Partner finden Ihre freigegebenen Geräte und fragen sie hier an.', icon: Handshake, noMatch: 'Kein Verleih passt zu Suche und Status.' },
}
const groups: Record<string, { label: string; match: (entry: LoanEntry) => boolean }> = {
  open: { label: 'Nicht abgeschlossen', match: () => true },
  waiting: { label: 'Zu beantworten', match: entry => entry.role === 'lender' ? entry.wish_open && !entry.proposal : entry.proposal },
  overdue: { label: 'Rückgabe überfällig', match: isLate },
  out: { label: 'Geräte unterwegs', match: isOut },
}

/** Alles, was die eigene Firma leiht oder verleiht; auch auf der Engpass-Seite. */
export function LoansPanel({ role }: { role: LoanRole }) {
  const { manage } = usePermissions(), view = views[role]
  const [search, setSearch] = useState(''), [group, setGroup] = useState('open'), [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false), [asking, setAsking] = useState<'' | 'goods' | 'staff'>(''), [selected, setSelected] = useState<Pick<LoanEntry, 'source' | 'id'> | null>(null)
  const done = group === 'done', term = search.trim()
  const open = useQuery({ queryKey: loanKeys.open(role), queryFn: () => loanService.open(role), refetchInterval: REFRESH })
  const finished = useQuery({ queryKey: loanKeys.finished(role, term, page), queryFn: () => loanService.finished(role, term, page), enabled: done, placeholderData: keepPreviousData })

  if (open.isPending) return <SkeletonTable rows={5} columns={6} />
  if (open.error) return <ErrorState title={view.failed} description={wireError(open.error)} onRetry={() => void open.refetch()} />

  const all = open.data, count = (match: (entry: LoanEntry) => boolean) => all.filter(match).length
  const rows = done ? finished.data?.rows ?? [] : all.filter(entry => groups[group].match(entry) && `${entry.title} ${entry.partner_name} ${entry.project_name}`.toLocaleLowerCase('de').includes(term.toLocaleLowerCase('de')))
  const stats: [string, number][] = role === 'lender'
    ? [['Zu beantworten', count(groups.waiting.match)], ['Zugesagt', count(entry => entry.status === 'confirmed')], ['Beim Partner', count(isOut)], ['Rückgabe überfällig', count(isLate)]]
    : [['Offene Anfragen', count(entry => entry.status === 'pending' || entry.status === 'requested')], ['Bestätigt', count(entry => entry.status === 'approved' || entry.status === 'confirmed')], ['Material bei uns', count(isOut)], ['Rückgabe überfällig', count(isLate)]]

  return (
    <>
      <div className="module-stats">
        {stats.map(([label, value]) => <div key={label} className="module-card"><span className="module-hint">{label}</span><strong>{value}</strong></div>)}
      </div>
      {role === 'borrower' && manage && <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={() => setCreating(true)}>Zumietung anlegen</button>
        <button type="button" className="btn btn--secondary" onClick={() => setAsking('staff')}>Personal anfragen</button>
        <button type="button" className="btn btn--primary" onClick={() => setAsking('goods')}>Beim Partner suchen</button>
      </div>}
      <div className="module-filters">
        <Input id="rental-search" type="search" maxLength={100} label="Material, Partner oder Projekt suchen" value={search} onChange={event => { setSearch(event.target.value); setPage(1) }} />
        <Select id="rental-filter" label="Status" value={group} onChange={event => { setGroup(event.target.value); setPage(1) }}
          options={[...Object.entries(groups).map(([value, { label }]) => ({ value, label })), { value: 'done', label: 'Abgeschlossen' }]} />
      </div>
      {done && finished.isPending ? <SkeletonTable rows={3} columns={6} />
        : done && finished.error ? <ErrorState title={view.failed} description={wireError(finished.error)} onRetry={() => void finished.refetch()} />
        : rows.length > 0 ? <LoanTable entries={rows} onOpen={setSelected} />
        : all.length === 0 && group === 'open' ? <EmptyState icon={view.icon} title={view.none} description={view.hint} />
        : <p className="module-hint">{view.noMatch}</p>}
      {done && finished.data && <Pager page={page} perPage={FINISHED_PAGE} total={finished.data.total} onChange={setPage} />}
      {creating && <SubRentalForm onClose={() => setCreating(false)} onSaved={saved => { setCreating(false); setSelected({ source: 'manual', id: saved.id }) }} />}
      {asking === 'goods' && <PartnerSearch onClose={() => setAsking('')} />}
      {asking === 'staff' && <StaffRequest onClose={() => setAsking('')} onSent={loan => setSelected({ source: 'loan', id: loan.id })} />}
      {selected?.source === 'manual' && <SubRentalDetail id={selected.id} onClose={() => setSelected(null)} />}
      {selected?.source === 'loan' && <LoanDetail id={selected.id} onClose={() => setSelected(null)} />}
    </>
  )
}
