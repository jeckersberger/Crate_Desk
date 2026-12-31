import { useState } from 'react'
import { Select } from '../../components/Form/Select'
import { Modal } from '../../components/Modal/Modal'
import { contactPersonsApi, customersApi } from '../../services/customers'
import { wireError } from '../../services/moduleWire'
import { guessField, IMPORT_FIELDS, importRow, readCsv, type CsvTable, type ImportField } from './contactCsv'

interface Report { imported: number; problems: string[] }

export default function ContactImport({ onClose, onImported }: { onClose: () => void; onImported: () => void }) {
  const [table, setTable] = useState<CsvTable | null>(null)
  const [fields, setFields] = useState<(ImportField | '')[]>([])
  const [error, setError] = useState('')
  const [progress, setProgress] = useState<number | null>(null)
  const [report, setReport] = useState<Report | null>(null)
  const running = progress !== null

  const choose = async (file: File | undefined) => {
    setError('')
    if (!file) return
    try {
      const next = await readCsv(file)
      setTable(next)
      setFields(next.headers.map(guessField))
    } catch (failure) { setError(wireError(failure)) }
  }

  const named = fields.includes('company_name') || fields.includes('last_name') || fields.includes('first_name')
  const doubled = fields.some((field, index) => field !== '' && fields.indexOf(field) !== index)

  const run = async () => {
    if (!table) return
    const result: Report = { imported: 0, problems: [] }
    setProgress(0)
    for (const [index, cells] of table.rows.entries()) {
      const line = index + 2
      const row = importRow(cells, fields, line)
      if (!row) result.problems.push(`Zeile ${line}: übersprungen, kein Name`)
      else {
        try {
          const customer = await customersApi.create(row.customer)
          result.imported += 1
          if (row.person) {
            await contactPersonsApi.create(customer.id, row.person).catch(failure => { result.problems.push(`Zeile ${line}: Kontakt übernommen, Ansprechpartner nicht. ${wireError(failure)}`) })
          }
        } catch (failure) { result.problems.push(`Zeile ${line}: ${wireError(failure)}`) }
      }
      setProgress(index + 1)
    }
    setProgress(null)
    setReport(result)
    onImported()
  }

  return (
    <Modal isOpen onClose={running ? () => undefined : onClose} title="Kontakte aus CSV übernehmen" size="lg">
      <div className="module-ui">
        {report ? (
          <>
            <p role="status">{report.imported} von {table?.rows.length} Kontakten übernommen.</p>
            {report.problems.length > 0 && <ul className="module-alert">{report.problems.map(problem => <li key={problem}>{problem}</li>)}</ul>}
            <div className="module-actions"><button type="button" className="btn btn--primary" onClick={onClose}>Schließen</button></div>
          </>
        ) : !table ? (
          <label className="module-card">Datei auswählen<input type="file" accept=".csv,text/csv" onChange={event => void choose(event.target.files?.[0])} /><span className="module-hint">Die erste Zeile muss die Spaltennamen enthalten.</span></label>
        ) : (
          <>
            <p className="module-hint">{table.rows.length} Zeilen gefunden. Bitte prüfen, welche Spalte wohin gehört. Bereits vorhandene Kontakte werden nicht erkannt und doppelt angelegt.</p>
            <div className="module-grid">
              {table.headers.map((header, index) => (
                <Select key={index} id={`import-${index}`} label={`${header || `Spalte ${index + 1}`} (z. B. ${table.rows[0][index]?.trim().slice(0, 30) || 'leer'})`} placeholder="Nicht übernehmen" options={IMPORT_FIELDS} value={fields[index]} disabled={running}
                  onChange={event => setFields(current => current.map((field, position) => position === index ? event.target.value as ImportField | '' : field))} />
              ))}
            </div>
            {!named && <p className="module-alert" role="alert">Bitte mindestens den Namen oder Vor- und Nachnamen zuordnen.</p>}
            {doubled && <p className="module-alert" role="alert">Ein Feld ist mehreren Spalten zugeordnet.</p>}
            {running && <p role="status">{progress} von {table.rows.length} Zeilen verarbeitet…</p>}
            <div className="module-actions">
              <button type="button" className="btn btn--secondary" onClick={() => setTable(null)} disabled={running}>Andere Datei</button>
              <button type="button" className="btn btn--primary" onClick={() => void run()} disabled={running || !named || doubled}>{table.rows.length} Zeilen übernehmen</button>
            </div>
          </>
        )}
        {error && <p className="module-alert" role="alert">{error}</p>}
      </div>
    </Modal>
  )
}
