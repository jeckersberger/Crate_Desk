import { useState, type DragEvent } from 'react'
import { usePermissions } from '../../services/roles'
import { Alert, Card, PageHead } from './maintenanceViews'
import { recall, remember, suggest, type ImportSettings } from './echeckImport/columns'
import { ImportPreview } from './echeckImport/ImportPreview'
import { MappingForm } from './echeckImport/MappingForm'
import { readTable } from './echeckImport/readTable'
import { groupOf, useECheckImport } from './echeckImport/useECheckImport'
import '../../styles/modulePage.scss'
import './Maintenance.scss'

interface Loaded { name: string; table: string[][]; settings: ImportSettings; mapped: boolean; known: boolean }

export default function ECheckImportPage() {
  const { manage } = usePermissions()
  const [file, setFile] = useState<Loaded | null>(null), [reading, setReading] = useState(false), [over, setOver] = useState(false), [error, setError] = useState('')
  const work = useECheckImport()
  const busy = work.phase === 'checking' || work.phase === 'importing'
  const count = (group: ReturnType<typeof groupOf>) => work.rows.filter(row => groupOf(row) === group).length
  const ready = count('ready'), saved = count('saved'), open = count('check')
  const incomplete = work.rows.filter(row => row.outcome?.result === 'pending' && groupOf(row) === 'ready').length
  const locked = new Set(work.rows.filter(row => row.outcome?.status === 'saved' && row.outcome.hold).map(row => row.device?.id)).size

  const load = async (chosen: File | undefined) => {
    if (!chosen) return
    setError(''); setReading(true); setFile(null); work.reset()
    try {
      const table = await readTable(chosen), known = recall(table), settings = known ?? suggest(table)
      setFile({ name: chosen.name, table, settings, mapped: !!known, known: !!known })
      if (known) void work.check(table, known)
    } catch (failure) { setError(failure instanceof Error ? failure.message : 'Die Datei konnte nicht gelesen werden.') } finally { setReading(false) }
  }
  const apply = (settings: ImportSettings) => {
    if (!file) return
    remember(file.table[settings.header], settings)
    setFile({ ...file, settings, mapped: true, known: false })
    void work.check(file.table, settings)
  }
  const drop = (event: DragEvent) => { event.preventDefault(); setOver(false); if (!busy) void load(event.dataTransfer.files[0]) }

  const head = <PageHead title="E-Checks importieren" back={{ to: '/maintenance?tab=echecks', label: 'Wartung' }} hint="Prüfungen aus der Datei eines Messgeräts übernehmen" />
  if (!manage) return <div className="module-ui">{head}<Alert>E-Checks können nur Administratoren und Manager importieren.</Alert></div>
  return (
    <div className="module-ui">
      {head}
      <div className={`module-card echeck-drop${over ? ' echeck-drop--over' : ''}`} onDragOver={event => { event.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)} onDrop={drop}>
        <label htmlFor="echeck-file"><strong>Datei des Messgeräts</strong></label>
        <input id="echeck-file" type="file" accept=".csv,.txt,.tsv,.xlsx" disabled={busy || reading} onChange={event => { void load(event.target.files?.[0]); event.target.value = '' }} />
        <p className="module-hint">{file ? file.name : 'CSV oder Excel (.xlsx), auch zum Hierherziehen. Dieselbe Datei darf mehrmals eingelesen werden, vorhandene Prüfungen werden erkannt.'}</p>
      </div>
      {error && <Alert>{error}</Alert>}
      {file && !file.mapped && <MappingForm key={file.name} table={file.table} initial={file.settings} onDone={apply} />}
      {file?.mapped && (
        <Card title="Vorschau" actions={work.phase !== 'done' && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => { work.reset(); setFile({ ...file, mapped: false }) }}>Zuordnung ändern</button>}>
          {file.known && work.phase !== 'done' && <p className="module-hint">Die Spalten sind vom letzten Mal bekannt.</p>}
          {busy && <p role="status">{work.phase === 'checking' ? 'Datei wird geprüft…' : `${work.progress.done} von ${work.progress.total} Prüfungen übernommen…`}</p>}
          {work.error && <Alert>{work.error} {work.rows.some(row => row.test && row.device && !row.outcome) && <button type="button" className="btn btn--sm btn--secondary" onClick={() => void work.recheck()}>Erneut prüfen</button>}</Alert>}
          {work.phase === 'done' && <div role="status"><strong>{saved === 1 ? '1 Prüfung übernommen.' : `${saved} Prüfungen übernommen.`}</strong>
            {locked > 0 && <p className="is-warning">{locked === 1 ? '1 Gerät ist nicht bestanden und für den Verleih gesperrt.' : `${locked} Geräte sind nicht bestanden und für den Verleih gesperrt.`}</p>}
            {open > 0 && <p>{open === 1 ? '1 Zeile wurde nicht übernommen.' : `${open} Zeilen wurden nicht übernommen.`}</p>}</div>}
          {!busy && incomplete > 0 && <Alert>{incomplete === 1 ? '1 Prüfung ist unvollständig' : `${incomplete} Prüfungen sind unvollständig`}: Sichtprüfung, Funktionsprüfung oder Messwert fehlt. Das Gerät gilt damit nicht als geprüft. Unter „Zuordnung ändern“ lässt sich die Sicht- und Funktionsprüfung bestätigen.</Alert>}
          <ImportPreview rows={work.rows} busy={busy} onChoose={(row, device) => void work.choose(row, device)} onAllow={work.allow} />
          {ready > 0 && <div className="module-actions"><button type="button" className="btn btn--primary" disabled={busy} onClick={() => void work.save()}>{work.phase === 'importing' ? 'Wird übernommen…' : ready === 1 ? '1 Prüfung übernehmen' : `${ready} Prüfungen übernehmen`}</button></div>}
        </Card>
      )}
    </div>
  )
}
