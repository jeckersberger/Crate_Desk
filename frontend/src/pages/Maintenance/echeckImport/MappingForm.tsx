import { useId, useState, type FormEvent } from 'react'
import { Input } from '../../../components/Form/Input'
import { Select } from '../../../components/Form/Select'
import { STANDARD_LABELS } from '../../../services/maintenance'
import { Alert, Card } from '../maintenanceViews'
import { FIELDS, UNITS, missingFields, suggest, type Field, type ImportSettings, type Measured } from './columns'

const MONTHS = [[0, 'Nicht eintragen'], [6, 'Nach 6 Monaten'], [12, 'Nach 12 Monaten'], [24, 'Nach 24 Monaten'], [36, 'Nach 36 Monaten'], [48, 'Nach 48 Monaten']] as const
const isMeasured = (field: Field): field is Measured => field in UNITS

export function MappingForm({ table, initial, onDone }: { table: string[][]; initial: ImportSettings; onDone: (settings: ImportSettings) => void }) {
  const id = useId()
  const [settings, setSettings] = useState(initial), [problem, setProblem] = useState('')
  const { mapping } = settings, headers = table[settings.header], sample = table.slice(settings.header + 1).find(row => row.some(Boolean)) ?? []
  const change = (part: Partial<ImportSettings>) => { setSettings(current => ({ ...current, ...part })); setProblem('') }
  const columns = headers.map((header, index) => ({ value: String(index), label: `${header || `Spalte ${index + 1}`}${sample[index] ? ` (${sample[index].slice(0, 30)})` : ''}` }))
  const unmapped = (field: Field) => mapping[field] === undefined
  const map = (field: Field, value: string) => {
    const next = { ...mapping }
    if (value === '') delete next[field]
    else next[field] = Number(value)
    change({ mapping: next })
  }
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const missing = missingFields(mapping)
    if (missing.length) return setProblem(`Bitte noch zuordnen: ${missing.join(', ')}.`)
    if (unmapped('inspector') && !settings.inspector.trim()) return setProblem('Bitte den Namen des Prüfers angeben.')
    if (settings.ownLimit && !settings.limitReason.trim()) return setProblem('Bitte den eigenen Grenzwert begründen, zum Beispiel mit der Leitungslänge.')
    onDone(settings)
  }
  return (
    <form className="echeck-form" onSubmit={submit} noValidate>
      <Card title="Spalten zuordnen">
        <p className="module-hint">CrateDesk merkt sich die Zuordnung in diesem Browser. Die nächste Datei mit denselben Überschriften geht direkt zur Vorschau.</p>
        {table.length > 2 && <div className="module-grid"><Select id={`${id}-header`} label="Überschriften stehen in" value={settings.header}
          options={table.slice(0, Math.min(20, table.length - 1)).flatMap((row, index) => row.some(Boolean) ? [{ value: index, label: `Zeile ${index + 1}: ${row.filter(Boolean).slice(0, 4).join(', ').slice(0, 60)}` }] : [])}
          onChange={event => setSettings(suggest(table, Number(event.target.value)))} /></div>}
        <div className="module-grid">
          {FIELDS.map(({ field, label, hint, required }) => (
            <div key={field} className="echeck-column">
              <Select id={`${id}-${field}`} label={required ? `${label} *` : label} placeholder={required ? 'Bitte auswählen' : 'Nicht in der Datei'} options={columns} value={mapping[field] ?? ''} onChange={event => map(field, event.target.value)} />
              {isMeasured(field) && !unmapped(field) && <Select id={`${id}-${field}-unit`} label={`Einheit ${label}`} value={settings.units[field]} options={Object.keys(UNITS[field]).map(value => ({ value, label: value }))}
                onChange={event => change({ units: { ...settings.units, [field]: event.target.value } })} />}
              {hint && <p className="module-hint">{hint}</p>}
            </div>
          ))}
        </div>
      </Card>
      <Card title="Angaben, die in der Datei fehlen">
        <div className="module-grid">
          <Input id={`${id}-default-inspector`} label={unmapped('inspector') ? 'Name des Prüfers *' : 'Name des Prüfers, wenn die Spalte leer ist'} maxLength={120} value={settings.inspector} onChange={event => change({ inspector: event.target.value })} />
          <Input id={`${id}-default-device`} label="Messgerät" maxLength={120} value={settings.device} onChange={event => change({ device: event.target.value })} />
          <Select id={`${id}-standard`} label="Prüfnorm" value={settings.standard} options={[...Object.entries(STANDARD_LABELS).map(([value, label]) => ({ value, label })), { value: '', label: 'Keine Angabe' }]}
            onChange={event => change({ standard: event.target.value as ImportSettings['standard'] })} />
          <Select id={`${id}-months`} label="Nächste Prüfung, wenn kein Termin angegeben ist" value={settings.months} options={MONTHS.map(([value, label]) => ({ value, label }))} onChange={event => change({ months: Number(event.target.value) })} />
        </div>
        {(unmapped('visual') || unmapped('functional')) && <label className="maintenance-check">
          <input type="checkbox" checked={settings.inspected} onChange={event => change({ inspected: event.target.checked })} />
          <span>Sicht- und Funktionsprüfung wurden bei allen bestandenen Geräten gemacht und waren in Ordnung. Ohne diese Bestätigung gelten die Protokolle als unvollständig.</span>
        </label>}
        {!unmapped('conductor') && <label className="maintenance-check">
          <input type="checkbox" checked={settings.ownLimit} onChange={event => change({ ownLimit: event.target.checked })} />
          <span>Das Messgerät hat beim Schutzleiter mit eigenen Grenzwerten geprüft, zum Beispiel bei langen Leitungen. Bestandene Werte über 0,3 Ω werden dann bis höchstens 1 Ω übernommen.</span>
        </label>}
        {settings.ownLimit && <Input id={`${id}-reason`} label="Begründung des Grenzwerts *" maxLength={300} value={settings.limitReason} onChange={event => change({ limitReason: event.target.value })} />}
        {problem && <Alert>{problem}</Alert>}
        <div className="module-actions"><button type="submit" className="btn btn--primary">Weiter zur Vorschau</button></div>
      </Card>
    </form>
  )
}
