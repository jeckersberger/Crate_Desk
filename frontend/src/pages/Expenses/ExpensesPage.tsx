import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { expenseApi, expenseCategoryApi } from '../../services/expense'
import { formatMoney } from '../../services/finance'
import { usePermissions } from '../../services/roles'
import { EXPENSE_STATUS_LABELS, type Expense } from '../../types/expense'
import { FinancePage, Loaded, Pager, showDay, Stats } from '../Invoices/financeViews'
import { ExpenseBadge } from './ExpenseBadge'
import { ExpenseCategories } from './ExpenseCategories'
import { ExpenseDetail } from './ExpenseDetail'
import { ExpenseForm } from './ExpenseForm'
import { IncomeStatement } from './IncomeStatement'
import { IncomingInvoiceDetail } from './IncomingInvoiceDetail'
import { IncomingInvoices } from './IncomingInvoices'
import { ReceiptInput } from './Receipts'
import { RecurringExpenses } from './RecurringExpenses'

const PER_PAGE = 25

export function ExpenseTable({ expenses, categoryName }: { expenses: Expense[]; categoryName?: (id: string) => string }) {
  return (
    <div className="module-table-wrap"><table className="module-table">
      <thead><tr><th>Ausgabe</th><th>Datum</th><th>Bezahlt am</th>{categoryName && <th>Kategorie</th>}<th>Status</th><th>Belege</th><th className="is-number">Brutto</th></tr></thead>
      <tbody>
        {expenses.map(expense => (
          <tr key={expense.id}>
            <td><Link to={`/expenses?id=${expense.id}`}>{expense.description}</Link>{(expense.vendor || expense.recurring_id) && <small>{[expense.vendor, expense.recurring_id && 'Wiederkehrend'].filter(Boolean).join(' · ')}</small>}</td>
            <td>{showDay(expense.expense_date)}</td>
            <td>{expense.paid_date ? showDay(expense.paid_date) : 'Offen'}</td>
            {categoryName && <td>{categoryName(expense.category_id)}</td>}
            <td><ExpenseBadge status={expense.status} doubtful={expense.review_fields.length > 0} /></td>
            <td>{expense.receipt_count || 'Fehlt'}</td>
            <td className="is-number">{formatMoney(expense.amount)}</td>
          </tr>
        ))}
      </tbody>
    </table></div>
  )
}

function ExpenseList({ manage, onCreate }: { manage: boolean; onCreate: () => void }) {
  const [term, setTerm] = useState(''), [page, setPage] = useState(1)
  const [filter, setFilter] = useState({ q: '', status: '', category_id: '', from: '', to: '' })
  const change = (values: Partial<typeof filter>) => { setFilter(current => ({ ...current, ...values })); setPage(1) }
  useEffect(() => {
    const timer = setTimeout(() => { setFilter(current => ({ ...current, q: term.trim() })); setPage(1) }, 300)
    return () => clearTimeout(timer)
  }, [term])
  const { status, ...rest } = filter
  const active = Object.fromEntries(Object.entries({ ...rest, ...(status === 'review' ? { review: 'true' } : { status }) }).filter(([, value]) => value))
  const expenses = useQuery({ queryKey: ['finance', 'expenses', active, page], queryFn: () => expenseApi.list(active, page, PER_PAGE), placeholderData: keepPreviousData })
  const summary = useQuery({ queryKey: ['finance', 'expense-summary', active], queryFn: () => expenseApi.summary(active), placeholderData: keepPreviousData })
  const categories = useQuery({ queryKey: ['finance', 'expense-categories'], queryFn: expenseCategoryApi.list })
  const categoryName = (id: string) => !id ? 'Ohne Kategorie' : categories.data?.find(category => category.id === id)?.name ?? '—'
  const filtered = Object.keys(active).length > 0
  return (
    <>
      <Loaded query={summary} failed="Summen konnten nicht geladen werden">
        {data => <Stats label="Summen" cards={[
          ['Ausgaben brutto', formatMoney(data.gross), `${data.count} Belege ohne abgelehnte, ${filter.from || filter.to ? 'im gewählten Zeitraum' : 'laufendes Jahr'}`], ['Netto', formatMoney(data.net)], ['Enthaltene USt.', formatMoney(data.vat)],
        ]} />}
      </Loaded>
      <div className="module-filters">
        <Input id="expense-search" type="search" label="Suche" placeholder="Beschreibung, Lieferant oder Belegnummer" maxLength={200} value={term} onChange={event => setTerm(event.target.value)} />
        <Select id="expense-status" label="Status" value={filter.status} options={[{ value: '', label: 'Alle' }, ...Object.entries(EXPENSE_STATUS_LABELS).map(([value, label]) => ({ value, label })), { value: 'review', label: 'Unsicher gelesen' }]} onChange={event => change({ status: event.target.value })} />
        <Select id="expense-category" label="Kategorie" value={filter.category_id} options={[{ value: '', label: 'Alle' }, ...(categories.data ?? []).map(category => ({ value: category.id, label: category.name }))]} onChange={event => change({ category_id: event.target.value })} />
        <Input id="expense-from" type="date" label="Von" value={filter.from} onChange={event => change({ from: event.target.value })} />
        <Input id="expense-to" type="date" label="Bis" value={filter.to} onChange={event => change({ to: event.target.value })} />
      </div>
      <Loaded query={expenses} failed="Ausgaben konnten nicht geladen werden">
        {data => data.items.length === 0
          ? <EmptyState title={filtered ? 'Keine passenden Ausgaben' : 'Noch keine Ausgaben'} description={filtered ? 'Bitte Suche oder Filter ändern.' : 'Erfassen Sie Rechnungen und Belege Ihrer Lieferanten.'} actionLabel={!filtered && manage ? 'Erste Ausgabe erfassen' : undefined} onAction={onCreate} />
          : <><ExpenseTable expenses={data.items} categoryName={categoryName} /><Pager page={page} perPage={PER_PAGE} total={data.total} onChange={setPage} /></>}
      </Loaded>
    </>
  )
}

const tabs = [['list', 'Ausgaben'], ['recurring', 'Wiederkehrend'], ['incoming', 'E-Rechnungen'], ['income', 'Steuer (EÜR)'], ['categories', 'Kategorien']] as const

function ExpensesPage() {
  const { manage } = usePermissions()
  const [params, setParams] = useSearchParams()
  const [creating, setCreating] = useState(false), [receipt, setReceipt] = useState<File | null>(null)
  const close = () => { setCreating(false); setReceipt(null) }
  const id = params.get('id'), incoming = params.get('incoming'), tab = tabs.find(([key]) => key === params.get('view'))?.[0] ?? 'list'
  if (id) return <ExpenseDetail key={id} id={id} onBack={() => setParams({}, { replace: true })} />
  if (incoming) return <IncomingInvoiceDetail key={incoming} id={incoming} onBack={() => setParams({ view: 'incoming' }, { replace: true })} />
  return (
    <FinancePage title="Ausgaben" hint="Belege erfassen, prüfen und auswerten" actions={manage && <><ReceiptInput label="Beleg einlesen" small={false} onFile={setReceipt} /><button type="button" className="btn btn--primary" onClick={() => setCreating(true)}>+ Neue Ausgabe</button></>}>
      <div className="module-tabs" role="tablist" aria-label="Ansicht">
        {tabs.map(([key, label]) => <button key={key} type="button" role="tab" aria-selected={tab === key} onClick={() => setParams(key === 'list' ? {} : { view: key }, { replace: true })}>{label}</button>)}
      </div>
      {tab === 'income' ? <IncomeStatement /> : tab === 'categories' ? <ExpenseCategories manage={manage} /> : tab === 'recurring' ? <RecurringExpenses manage={manage} />
        : tab === 'incoming' ? <IncomingInvoices manage={manage} onOpen={invoice => setParams({ incoming: invoice.id })} /> : <ExpenseList manage={manage} onCreate={() => setCreating(true)} />}
      {(creating || receipt) && <ExpenseForm receipt={receipt} onClose={close} onSaved={expense => { close(); setParams({ id: expense.id }) }} />}
    </FinancePage>
  )
}

export default ExpensesPage
