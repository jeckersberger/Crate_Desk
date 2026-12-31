import { useState, type ReactNode } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { counted } from '../../services/finance'
import { downloadCSV, generateCSV } from '../../utils/csvExport'
import { Card } from '../Invoices/financeViews'

export interface Column<T> {
  key: string
  label: string
  /** Sortierwert; Zahlen stehen rechts und beginnen absteigend. */
  value: (row: T) => string | number
  show?: (row: T) => ReactNode
  /** Text für die CSV-Datei, sonst der Sortierwert. */
  csv?: (row: T) => string
}

interface ReportTableProps<T> {
  title: string
  rows: T[]
  columns: Column<T>[]
  rowKey: (row: T) => string
  /** Spalte, nach der die Liste anfangs sortiert ist. */
  start: string
  startDescending?: boolean
  empty: string
  fileName: string
  /** Bezeichnung der Einträge in Ein- und Mehrzahl. */
  noun: [string, string]
  note?: ReactNode
}

const compare = (a: string | number, b: string | number) => typeof a === 'number' && typeof b === 'number' ? a - b : String(a).localeCompare(String(b), 'de', { numeric: true })

/** Sortier- und durchsuchbare Auswertung; die CSV-Datei enthält genau die angezeigten Zeilen. */
export function ReportTable<T>({ title, rows, columns, rowKey, start, startDescending = false, empty, fileName, noun, note }: ReportTableProps<T>) {
  const [sort, setSort] = useState({ key: start, down: startDescending }), [term, setTerm] = useState('')
  const column = columns.find(entry => entry.key === sort.key) ?? columns[0]
  const isNumber = (entry: Column<T>) => rows.length > 0 && typeof entry.value(rows[0]) === 'number'
  const needle = term.trim().toLowerCase()
  const found = needle ? rows.filter(row => columns.some(entry => { const value = entry.value(row); return typeof value === 'string' && value.toLowerCase().includes(needle) })) : rows
  const shown = [...found].sort((a, b) => compare(column.value(a), column.value(b)) * (sort.down ? -1 : 1))
  const pick = (key: string) => setSort(current => current.key === key ? { key, down: !current.down } : { key, down: isNumber(columns.find(entry => entry.key === key)!) })
  const exportRows = () => downloadCSV(generateCSV(columns, shown.map(row => Object.fromEntries(columns.map(entry => [entry.key, entry.csv ? entry.csv(row) : String(entry.value(row))])))), fileName)

  if (rows.length === 0) return <Card title={title}><p className="module-hint">{empty}</p></Card>
  return (
    <Card title={title} actions={<button type="button" className="btn btn--secondary btn--sm" disabled={shown.length === 0} onClick={exportRows}>Als CSV herunterladen</button>}>
      {note}
      <div className="module-filters report-filters">
        <Input id="report-search" type="search" label="In der Liste suchen" value={term} onChange={event => setTerm(event.target.value)} />
        <Select id="report-sort" label="Sortieren nach" value={column.key} options={columns.map(entry => ({ value: entry.key, label: entry.label }))} onChange={event => pick(event.target.value)} />
      </div>
      <p className="module-hint" role="status">{needle ? `${shown.length} von ${counted(rows.length, ...noun)}` : counted(rows.length, ...noun)}</p>
      <div className="module-table-wrap" tabIndex={0} role="region" aria-label={`${title}: Tabelle`}>
        <table className="module-table report-table">
          <thead><tr>{columns.map(entry => (
            <th key={entry.key} className={isNumber(entry) ? 'is-number' : undefined} aria-sort={entry.key === column.key ? sort.down ? 'descending' : 'ascending' : undefined}>
              <button type="button" onClick={() => pick(entry.key)}>{entry.label}<span aria-hidden="true">{entry.key === column.key ? sort.down ? ' ▼' : ' ▲' : ''}</span></button>
            </th>
          ))}</tr></thead>
          <tbody>{shown.map(row => <tr key={rowKey(row)}>{columns.map(entry => <td key={entry.key} data-label={entry.label} className={isNumber(entry) ? 'is-number' : undefined}>{entry.show ? entry.show(row) : entry.value(row)}</td>)}</tr>)}</tbody>
        </table>
      </div>
    </Card>
  )
}
