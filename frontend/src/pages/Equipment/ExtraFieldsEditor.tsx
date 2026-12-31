import { Input } from '../../components/Form/Input'
import type { ExtraField } from './extraFields'

export function ExtraFieldsEditor({ rows, onChange }: { rows: ExtraField[]; onChange: (rows: ExtraField[]) => void }) {
  const change = (index: number, part: Partial<ExtraField>) => onChange(rows.map((row, position) => position === index ? { ...row, ...part } : row))
  return (
    <details className="masterdata-extra" open={rows.length > 0 || undefined}>
      <summary>Weitere Angaben</summary>
      <p>Eigene Felder, zum Beispiel Farbe, Steckertyp oder Leuchtmittel.</p>
      {rows.map((row, index) => (
        <div key={index} className="masterdata-extra__row">
          <Input label={`Bezeichnung ${index + 1}`} maxLength={100} placeholder="z. B. Farbe" value={row.key} onChange={event => change(index, { key: event.target.value })} />
          <Input label={`Wert ${index + 1}`} maxLength={1000} placeholder="z. B. schwarz" value={row.value} onChange={event => change(index, { value: event.target.value })} />
          <button type="button" className="btn btn--secondary" aria-label={`Angabe ${index + 1} entfernen`} onClick={() => onChange(rows.filter((_, position) => position !== index))}>Entfernen</button>
        </div>
      ))}
      <button type="button" className="btn btn--secondary" onClick={() => onChange([...rows, { key: '', value: '' }])}>Angabe hinzufügen</button>
    </details>
  )
}
