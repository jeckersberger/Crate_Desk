import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { translated } from '../../i18n/runtime'
import { useIndustry } from '../../services/industry'
import { usePermissions } from '../../services/roles'
import type { ExtraField } from './extraFields'

/** Felder, die sich die Firma unter „Einstellungen → Branche“ für ihre Geräte ausgesucht hat. */
export function IndustryFields({ rows, onChange }: { rows: ExtraField[]; onChange: (rows: ExtraField[]) => void }) {
  const { fields } = useIndustry(), { admin } = usePermissions()
  if (!fields.length) return null
  const change = (name: string, value: string) => {
    const others = rows.filter(row => row.key !== name)
    onChange(value ? [...others, { key: name, value }] : others)
  }
  return <>
    <h2 className="form-section__title">Eigene Felder</h2>
    <div className="form-section__grid">
      {fields.map(({ name, kind }) => {
        const value = rows.find(row => row.key === name)?.value ?? ''
        // Ein älterer freier Text wie „März 2027“ bleibt lesbar, statt im Datumsfeld zu verschwinden.
        const asDate = kind === 'date' && (!value || /^\d{4}-\d{2}-\d{2}$/.test(value))
        return <Input key={name} label={translated(name)} type={asDate ? 'date' : 'text'} inputMode={kind === 'number' ? 'decimal' : undefined} maxLength={1000} value={value} onChange={event => change(name, event.target.value)} />
      })}
    </div>
    {admin && <p className="form-helper">Welche Felder hier stehen, legen Sie unter <Link to="/settings/industry">Einstellungen → Branche</Link> fest.</p>}
  </>
}
