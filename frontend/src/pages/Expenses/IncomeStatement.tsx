import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Select } from '../../components/Form/Select'
import { expenseCategoryApi } from '../../services/expense'
import { counted, financeDefaults, formatMoney, today } from '../../services/finance'
import { downloadCSV } from '../../utils/csvExport'
import { Card, Loaded, showDay, Stats } from '../Invoices/financeViews'
import { loadTaxYear, taxRowsCSV, type TaxCheck, type TaxOverview } from './taxYear'
import { dateWords } from '../../i18n/runtime'

const monthName = (month: string) => new Date(`${month}-01T12:00:00`).toLocaleDateString(dateWords(), { month: 'long' })

function Checks({ checks }: { checks: TaxCheck[] }) {
  return (
    <Card title="Vor der Steuererklärung prüfen">
      {checks.length === 0 ? <p className="module-hint">Keine offenen Punkte bei den Ausgaben.</p> : (
        <div className="module-table-wrap"><table className="module-table">
          <thead><tr><th>Ausgabe</th><th>Belegdatum</th><th>Was zu klären ist</th><th className="is-number">Brutto</th></tr></thead>
          <tbody>{checks.map(({ expense, reason }) => (
            <tr key={expense.id}><td><Link to={`/expenses?id=${expense.id}`}>{expense.description}</Link>{expense.vendor && <small>{expense.vendor}</small>}</td><td>{showDay(expense.expense_date)}</td><td>{reason}</td><td className="is-number">{formatMoney(expense.amount)}</td></tr>
          ))}</tbody>
        </table></div>
      )}
    </Card>
  )
}

function Overview({ data, year }: { data: TaxOverview; year: string }) {
  return (
    <>
      <Stats label="Jahreswerte" cards={[['Einnahmen', formatMoney(data.income)], ['Ausgaben', formatMoney(data.spent)], ['Ergebnis', formatMoney(data.income - data.spent)]]} />
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" disabled={data.rows.length === 0} onClick={() => downloadCSV(taxRowsCSV(data.rows), `Buchungen_${year}.csv`)}>Alle Buchungen als CSV</button>
        <span className="module-hint">{counted(data.rows.length, 'Buchung', 'Buchungen')}</span>
      </div>
      <Checks checks={data.checks} />
      <Card title="Ausgaben nach Kategorie">
        {data.categories.length === 0 ? <p className="module-hint">In diesem Jahr wurden keine freigegebenen Ausgaben bezahlt.</p> : <div className="module-table-wrap"><table className="module-table">
          <thead><tr><th>Kategorie</th><th className="is-number">Belege</th><th className="is-number">Netto</th><th className="is-number">USt.</th><th className="is-number">Brutto</th></tr></thead>
          <tbody>{data.categories.map(row => <tr key={row.name}><td>{row.name}</td><td className="is-number">{row.count}</td><td className="is-number">{formatMoney(row.net)}</td><td className="is-number">{formatMoney(row.vat)}</td><td className="is-number">{formatMoney(row.gross)}</td></tr>)}</tbody>
        </table></div>}
      </Card>
      <Card title="Monate">
        <div className="module-table-wrap"><table className="module-table">
          <thead><tr><th>Monat</th><th className="is-number">Einnahmen</th><th className="is-number">Ausgaben</th><th className="is-number">Ergebnis</th></tr></thead>
          <tbody>{data.months.map(row => <tr key={row.month}><td>{monthName(row.month)}</td><td className="is-number">{formatMoney(row.income)}</td><td className="is-number">{formatMoney(row.spent)}</td><td className={`is-number ${row.income < row.spent ? 'is-warning' : ''}`}>{formatMoney(row.income - row.spent)}</td></tr>)}</tbody>
        </table></div>
      </Card>
    </>
  )
}

/** Jahresübersicht für die Einnahmen-Überschuss-Rechnung: Es zählt der Tag, an dem Geld geflossen ist. */
export function IncomeStatement() {
  const current = Number(today().slice(0, 4))
  const [year, setYear] = useState(String(current))
  const query = useQuery({ queryKey: ['finance', 'tax-year', year], queryFn: () => loadTaxYear(year, expenseCategoryApi.list) })
  const defaults = useQuery({ queryKey: ['finance', 'defaults'], queryFn: financeDefaults })
  return (
    <>
      <div className="module-filters"><Select id="income-year" label="Jahr" value={year} options={Array.from({ length: 6 }, (_, index) => ({ value: String(current - index), label: String(current - index) }))} onChange={event => setYear(event.target.value)} /></div>
      <p className="module-hint">Einnahmen und freigegebene Ausgaben nach dem Tag der Zahlung, brutto. Die Übersicht ist eine Vorlage für Ihre Steuersoftware und enthält keine Abschreibungen, Fahrten oder Privatanteile.</p>
      {defaults.data && !defaults.data.taxFree && <div className="module-alert">Die Kleinunternehmerregelung ist in den Einstellungen nicht aktiv. Die Beträge enthalten deshalb Umsatzsteuer, die in der Steuererklärung getrennt anzugeben ist.</div>}
      <Loaded query={query} failed="Auswertung konnte nicht geladen werden">{data => <Overview data={data} year={year} />}</Loaded>
    </>
  )
}
