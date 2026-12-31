import { useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { expenseApi } from '../../../services/expense'
import { formatMoney, formatPercent } from '../../../services/finance'
import { invoicesApi, quotesApi } from '../../../services/invoices'
import { usePermissions } from '../../../services/roles'
import type { Project } from '../../../types/project'
import { DepositCard } from '../../Deposits/DepositCard'
import { ExpenseTable } from '../../Expenses/ExpensesPage'
import { Card, Loaded, showDay, Stats } from '../../Invoices/financeViews'
import { InvoiceTable } from '../../Invoices/InvoiceList'
import { projectRental } from '../../Invoices/rentalLines'
import { ProjectTrips } from './ProjectTrips'
import { QuoteTable } from '../../Quotes/QuotesPage'

const LIMIT = 100
const more = (total: number) => total > LIMIT && <p className="module-hint">Es werden die neuesten {LIMIT} von {total} Einträgen gezeigt.</p>

export function FinanceTab({ project }: { project: Project }) {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const filter = { project_id: project.id }
  const stats = useQuery({ queryKey: ['finance', 'project-stats', project.id], queryFn: async () => { const [invoices, expenses] = await Promise.all([invoicesApi.stats(filter), expenseApi.summary(filter)]); return { invoices, expenses } } })
  const invoices = useQuery({ queryKey: ['finance', 'project-invoices', project.id], queryFn: () => invoicesApi.list(filter, 1, LIMIT) })
  const quotes = useQuery({ queryKey: ['finance', 'project-quotes', project.id], queryFn: () => quotesApi.list(filter, 1, LIMIT) })
  const expenses = useQuery({ queryKey: ['finance', 'project-expenses', project.id], queryFn: () => expenseApi.list(filter, 1, LIMIT) })
  const rental = useQuery({ queryKey: ['finance', 'project-rental', project.id, project.customer_id, project.start_at, project.end_at, project.start_date, project.end_date], queryFn: () => projectRental(project) })
  const budget = Math.round((project.budget ?? 0) * 100)

  return (
    <div className="module-ui finance-ui">
      <Loaded query={stats} failed="Finanzübersicht konnte nicht geladen werden">
        {data => <Stats label="Finanzübersicht" cards={[
          ...(budget > 0 ? [['Budget', formatMoney(budget)] as const] : []),
          ['Berechnet', formatMoney(data.invoices.invoiced_gross), `${formatMoney(data.invoices.invoiced_net)} netto`], ['Bezahlt', formatMoney(data.invoices.received)],
          ['Offen', formatMoney(data.invoices.open_amount), data.invoices.overdue_amount > 0 ? `${formatMoney(data.invoices.overdue_amount)} überfällig` : undefined],
          ['Ausgaben', formatMoney(data.expenses.gross), `${data.expenses.count} Belege`], ['Ergebnis netto', formatMoney(data.invoices.invoiced_net - data.invoices.discount_net - data.expenses.net), data.invoices.discount_net ? 'berechnet abzüglich Skonto und Ausgaben' : 'berechnet abzüglich Ausgaben'],
        ]} />}
      </Loaded>
      <Card title="Mietpreis" actions={manage && <>
        <button type="button" className="btn btn--secondary" onClick={() => navigate(`/quotes/new?project=${project.id}`)}>Angebot erstellen</button>
        <button type="button" className="btn btn--primary" onClick={() => navigate(`/invoices/new?project=${project.id}`)}>Rechnung erstellen</button>
      </>}>
        <Loaded query={rental} failed="Mietpreis konnte nicht berechnet werden">
          {({ lines, discount }) => lines.length === 0 ? <p className="module-hint">Dem Projekt ist noch kein Gerät zugewiesen.</p> : <>
            <div className="module-table-wrap"><table className="module-table">
              <thead><tr><th>Equipment</th><th className="is-number">Menge</th><th className="is-number">Tage</th><th className="is-number">Preis je Stück</th><th className="is-number">Netto</th></tr></thead>
              <tbody>{lines.map(({ request, priced: { name, price, message } }, index) => <tr key={index}>
                <td>{name || 'Unbekanntes Gerät'}<small>{showDay(request.start)} bis {showDay(request.end)}</small><small>{price ? price.explanation.join(' · ') : message}</small></td>
                <td className="is-number">{request.quantity}</td><td className="is-number">{price?.days ?? '—'}</td><td className="is-number">{price ? formatMoney(price.unit_price) : 'Nicht hinterlegt'}</td><td className="is-number">{price ? formatMoney(price.total_net) : '—'}</td>
              </tr>)}</tbody>
            </table></div>
            <p><strong>Summe netto: {formatMoney(lines.reduce((sum, line) => sum + (line.priced.price?.total_net ?? 0), 0))}</strong>{discount > 0 && ` (mit ${formatPercent(discount)} Kundenrabatt)`}{lines.some(line => !line.priced.price) && ' (ohne Geräte ohne Mietpreis)'}</p>
          </>}
        </Loaded>
      </Card>
      {manage && <DepositCard project={project} />}
      <ProjectTrips projectId={project.id} />
      <Card title="Angebote"><Loaded query={quotes} failed="Angebote konnten nicht geladen werden">{data => data.items.length === 0 ? <p className="module-hint">Noch kein Angebot zu diesem Projekt.</p> : <><QuoteTable quotes={data.items} />{more(data.total)}</>}</Loaded></Card>
      <Card title="Rechnungen"><Loaded query={invoices} failed="Rechnungen konnten nicht geladen werden">{data => data.items.length === 0 ? <p className="module-hint">Noch keine Rechnung zu diesem Projekt.</p> : <><InvoiceTable invoices={data.items} />{more(data.total)}</>}</Loaded></Card>
      <Card title="Ausgaben"><Loaded query={expenses} failed="Ausgaben konnten nicht geladen werden">{data => data.items.length === 0 ? <p className="module-hint">Noch keine Ausgabe zu diesem Projekt.</p> : <><ExpenseTable expenses={data.items} />{more(data.total)}</>}</Loaded></Card>
    </div>
  )
}
