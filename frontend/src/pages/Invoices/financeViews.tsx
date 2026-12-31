import { Fragment, type ReactNode } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import { NavLink } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { formatMoney, formatPercent, formatQuantity, lineNet, type DocumentTotals } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import { displayCalendarDate } from '../../services/projectReads'
import { INVOICE_STATUS_LABELS, QUOTE_STATUS_LABELS, type DocumentItemInput, type Invoice, type InvoiceStatus, type QuoteStatus } from '../../types/invoice'
import '../../styles/modulePage.scss'
import { LineDetails } from './LineDetails'
import { headings } from './lineSections'
import './Finance.scss'

const areas = [['/invoices', 'Rechnungen'], ['/invoices/dunning', 'Mahnungen'], ['/quotes', 'Angebote'], ['/invoices/deposits', 'Kautionen'], ['/banking', 'Bank'], ['/expenses', 'Ausgaben'], ['/reports', 'Auswertungen']] as const

/** Rahmen jeder Finanzseite mit Überschrift, Bereichswechsel und Aktionen. */
export function FinancePage({ title, hint, actions, nav = true, children }: { title: string; hint?: ReactNode; actions?: ReactNode; nav?: boolean; children: ReactNode }) {
  return (
    <div className="module-ui finance-ui">
      <header className="module-head">
        <div><h1 className="page-title">{title}</h1>{hint && <p className="module-hint">{hint}</p>}</div>
        {actions && <div className="module-actions">{actions}</div>}
      </header>
      {nav && <nav className="finance-nav" aria-label="Finanzbereiche">{areas.map(([path, label]) => <NavLink key={path} to={path} end>{label}</NavLink>)}</nav>}
      {children}
    </div>
  )
}

/** Zeigt Laden und Fehler einheitlich und den Inhalt erst mit geprüften Daten. */
export function Loaded<T>({ query, failed, children }: { query: UseQueryResult<T>; failed: string; children: (data: T) => ReactNode }) {
  if (query.isPending) return <p role="status">Daten werden geladen…</p>
  if (query.error) return <ErrorState compact title={failed} description={wireError(query.error)} onRetry={() => void query.refetch()} />
  return <>{children(query.data as T)}</>
}

export function Card({ title, actions, children }: { title: string; actions?: ReactNode; children: ReactNode }) {
  return <section className="module-card" aria-label={title}><h2>{title}</h2>{children}{actions && <div className="module-actions">{actions}</div>}</section>
}

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return <div><dt>{label}</dt><dd>{children}</dd></div>
}

export function Stats({ label, cards }: { label: string; cards: (readonly [string, string | number, string?])[] }) {
  return (
    <div className="module-stats" role="group" aria-label={label}>
      {cards.map(([title, value, detail]) => <div key={title} className="module-card"><span className="module-hint">{title}</span><strong>{value}</strong>{detail && <span className="module-hint">{detail}</span>}</div>)}
    </div>
  )
}

export function Pager({ page, perPage, total, onChange }: { page: number; perPage: number; total: number; onChange: (page: number) => void }) {
  const pages = Math.max(1, Math.ceil(total / perPage))
  if (pages === 1) return null
  return (
    <nav className="finance-pager" aria-label="Seiten">
      <button type="button" className="btn btn--secondary btn--sm" disabled={page <= 1} onClick={() => onChange(page - 1)}>Zurück</button>
      <span>Seite {page} von {pages} · {total} Einträge</span>
      <button type="button" className="btn btn--secondary btn--sm" disabled={page >= pages} onClick={() => onChange(page + 1)}>Weiter</button>
    </nav>
  )
}

const badges: Partial<Record<InvoiceStatus | QuoteStatus, string>> = { partial_paid: 'partial', declined: 'rejected' }
export const InvoiceBadge = ({ status }: { status: InvoiceStatus }) => <StatusBadge status={badges[status] ?? status} label={INVOICE_STATUS_LABELS[status]} />
export const QuoteBadge = ({ status }: { status: QuoteStatus }) => <StatusBadge status={badges[status] ?? status} label={QUOTE_STATUS_LABELS[status]} />

export const showDay = (day: string) => day ? displayCalendarDate(day) : 'Nicht angegeben'
export const invoiceTitle = (invoice: Pick<Invoice, 'invoice_number'>) => invoice.invoice_number || 'Entwurf ohne Nummer'

export function ItemsTable({ items }: { items: (DocumentItemInput & { id?: string })[] }) {
  if (items.length === 0) return <p className="module-hint">Noch keine Positionen.</p>
  const discounted = items.some(item => item.discount_pct > 0), titles = headings(items)
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Beschreibung</th><th className="is-number">Menge</th><th className="is-number">Einzelpreis</th>{discounted && <th className="is-number">Rabatt</th>}<th className="is-number">USt.</th><th className="is-number">Netto</th></tr></thead>
        <tbody>
          {items.map((item, index) => (
            <Fragment key={item.id ?? index}>
              {titles[index] && <tr className="finance-heading"><th colSpan={discounted ? 6 : 5} scope="colgroup">{titles[index]}</th></tr>}
              <tr>
                <td className="module-text">{item.description}<LineDetails line={item} /></td>
                <td className="is-number">{formatQuantity(item.quantity)} {item.unit}</td>
                <td className="is-number">{formatMoney(item.unit_price)}</td>
                {discounted && <td className="is-number">{item.discount_pct ? formatPercent(item.discount_pct) : '—'}</td>}
                <td className="is-number">{formatPercent(item.vat_rate)}</td>
                <td className="is-number">{formatMoney(lineNet(item))}</td>
              </tr>
            </Fragment>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function TotalsList({ totals, discount, sumLabel = 'Gesamt', children }: { totals: DocumentTotals; discount: number; sumLabel?: string; children?: ReactNode }) {
  return (
    <dl className="finance-totals" aria-label="Summen">
      {discount > 0 && <div><dt>Gesamtrabatt</dt><dd>{formatPercent(discount)}</dd></div>}
      <div><dt>Netto</dt><dd>{formatMoney(totals.net)}</dd></div>
      {totals.groups.filter(group => group.rate > 0).map(group => <div key={group.rate}><dt>USt. {formatPercent(group.rate)} auf {formatMoney(group.net)}</dt><dd>{formatMoney(group.vat)}</dd></div>)}
      <div className="is-sum"><dt>{sumLabel}</dt><dd>{formatMoney(totals.gross)}</dd></div>
      {children}
    </dl>
  )
}
