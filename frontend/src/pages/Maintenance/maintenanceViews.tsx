import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { isOverdue, PRIORITY_LABELS, RESULT_LABELS, TASK_STATUS_LABELS } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'
import { displayCalendarDate } from '../../services/projectReads'
import type { MaintenanceTask, Page, TaskPriority, TaskStatus, TestResult } from '../../types/maintenance'

const currency = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' })
const decimal = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 4 })
export const formatCents = (cents: number) => currency.format(cents / 100)
export const formatNumber = (value: number) => decimal.format(value)
export const formatDay = (value: string | null) => value ? displayCalendarDate(value) : 'Offen'

const RESULT_COLORS: Record<TestResult, string> = { passed: 'done', conditional: 'pending', failed: 'overdue', pending: 'draft' }
const PRIORITY_COLORS: Record<TaskPriority, string> = { low: 'archived', medium: 'open', high: 'pending', critical: 'overdue' }
export const TaskStatusBadge = ({ status }: { status: TaskStatus }) => <StatusBadge status={status} label={TASK_STATUS_LABELS[status]} size="sm" />
export const PriorityBadge = ({ priority }: { priority: TaskPriority }) => <StatusBadge status={PRIORITY_COLORS[priority]} label={PRIORITY_LABELS[priority]} size="sm" />
export const ResultBadge = ({ result }: { result: TestResult }) => <StatusBadge status={RESULT_COLORS[result]} label={RESULT_LABELS[result]} size="sm" />

export const DueDate = ({ task }: { task: MaintenanceTask }) =>
  isOverdue(task) ? <span className="is-warning">{formatDay(task.due_date)} (überfällig)</span> : <>{formatDay(task.due_date)}</>

export function PageHead({ title, hint, back, children }: { title: string; hint?: ReactNode; back?: { to: string; label: string }; children?: ReactNode }) {
  return (
    <header className="module-head">
      <div>
        {back && <p className="module-hint"><Link to={back.to}>← {back.label}</Link></p>}
        <h1>{title}</h1>
        {hint && <p className="module-hint">{hint}</p>}
      </div>
      {children && <div className="module-actions">{children}</div>}
    </header>
  )
}

export function Card({ title, actions, children }: { title: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="module-card" aria-label={title}>
      <div className="module-head"><h2>{title}</h2>{actions && <div className="module-actions">{actions}</div>}</div>
      {children}
    </section>
  )
}

export function Facts({ rows }: { rows: [string, ReactNode][] }) {
  return <dl className="module-facts">{rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
}

export function Alert({ children }: { children: ReactNode }) {
  return <div role="alert" className="module-alert">{children}</div>
}

/** Lade- und Fehlerzustand einer Abfrage. */
export function QueryNotice({ query, what }: { query: { isLoading: boolean; error: unknown; refetch: () => unknown }; what: string }) {
  if (query.isLoading) return <p role="status" className="module-hint">{what} werden geladen…</p>
  if (!query.error) return null
  return (
    <Alert>
      {what} konnten nicht geladen werden. {wireError(query.error)}{' '}
      <button type="button" className="btn btn--sm btn--secondary" onClick={() => void query.refetch()}>Erneut laden</button>
    </Alert>
  )
}

export function Pager({ page, onChange }: { page: Page<unknown>; onChange: (page: number) => void }) {
  const last = Math.max(1, Math.ceil(page.total / page.perPage))
  if (last === 1) return null
  return (
    <nav className="module-actions" aria-label="Seiten">
      <span className="module-hint">Seite {page.page} von {last} ({page.total} Einträge)</span>
      <button type="button" className="btn btn--sm btn--secondary" disabled={page.page <= 1} onClick={() => onChange(page.page - 1)}>Zurück</button>
      <button type="button" className="btn btn--sm btn--secondary" disabled={page.page >= last} onClick={() => onChange(page.page + 1)}>Weiter</button>
    </nav>
  )
}

export function Tabs<T extends string>({ label, tabs, active, onChange }: { label: string; tabs: [T, string][]; active: T; onChange: (tab: T) => void }) {
  return (
    <div className="module-tabs" role="tablist" aria-label={label}>
      {tabs.map(([key, name]) => <button key={key} type="button" role="tab" aria-selected={key === active} onClick={() => onChange(key)}>{name}</button>)}
    </div>
  )
}

/** Kennzahl; ohne geladene Daten steht ein Strich statt einer erfundenen Null. */
export function Stat({ label, value, warn = false }: { label: string; value: number | undefined; warn?: boolean }) {
  return <div className="module-card"><span className="module-hint">{label}</span><strong className={warn && value ? 'is-warning' : undefined}>{value ?? '–'}</strong></div>
}
