import { useRef, useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import type { ReadingKind } from '../../config/industryProfiles'
import { conditionApi, formatReading, READING_KINDS, READING_MOMENTS, readingProblem, readingValue } from '../../services/condition'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import '../Maintenance/Maintenance.scss'
import '../../styles/modulePage.scss'

/** Zählerstände eines einzelnen Geräts. Erscheint nur, wenn die Kategorie welche vorsieht oder es schon welche gibt. */
export function ReadingsCard({ equipmentId }: { equipmentId: string }) {
  const client = useQueryClient(), { write } = usePermissions()
  const operation = useRef('')
  const [kind, setKind] = useState<ReadingKind | ''>(''), [value, setValue] = useState(''), [note, setNote] = useState('')
  const [lower, setLower] = useState(false), [problem, setProblem] = useState(''), [all, setAll] = useState(false)
  const query = useQuery({ queryKey: ['readings', equipmentId], queryFn: () => conditionApi.readings(equipmentId) })
  const { kinds = [], readings = [] } = query.data ?? {}
  const chosen = kind || kinds[0]
  const latest = (wanted: ReadingKind) => readings.find(reading => reading.kind === wanted)
  const entered = chosen ? readingValue(value, chosen) : null
  const before = chosen && latest(chosen)
  const drops = !!before && chosen !== 'fuel' && entered !== null && entered < before.value
  const changed = () => { operation.current = ''; setProblem(''); save.reset() }
  const save = useMutation({
    mutationFn: (input: { kind: ReadingKind; value: number }) => conditionApi.addReading(equipmentId, { ...input, moment: 'manual', note: note.trim(), lower: drops && lower }, operation.current ||= crypto.randomUUID()),
    onSuccess: () => { operation.current = ''; setValue(''); setNote(''); setLower(false); return client.invalidateQueries({ queryKey: ['readings', equipmentId] }) },
  })
  if (query.error) return <div className="detail-card module-ui"><h2 className="detail-card__title">Zählerstände</h2><p className="module-alert" role="alert">{wireError(query.error)}</p></div>
  if (!kinds.length && !readings.length) return null
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!chosen) return
    if (entered === null) return setProblem(readingProblem(chosen))
    save.mutate({ kind: chosen, value: entered })
  }
  const shown = all ? readings : readings.slice(0, 5)
  return (
    <section className="detail-card module-ui" aria-label="Zählerstände">
      <h2 className="detail-card__title">Zählerstände</h2>
      <dl className="module-facts">
        {(Object.keys(READING_KINDS) as ReadingKind[]).filter(name => kinds.includes(name) || latest(name)).map(name => {
          const reading = latest(name)
          return <div key={name}><dt>{READING_KINDS[name]}</dt><dd>{reading ? formatReading(reading.value, name) : 'Noch nicht erfasst'}</dd></div>
        })}
      </dl>
      {write && kinds.length > 0 && (
        <form onSubmit={submit} noValidate>
          <div className="module-grid">
            {kinds.length > 1 && <Select label="Was wurde abgelesen?" value={chosen} options={kinds.map(name => ({ value: name, label: READING_KINDS[name] }))} onChange={event => { setKind(event.target.value as ReadingKind); changed() }} />}
            <Input label="Neuer Stand" inputMode="decimal" value={value} error={problem} onChange={event => { setValue(event.target.value); changed() }} />
            <Input label="Bemerkung" maxLength={500} value={note} onChange={event => { setNote(event.target.value); changed() }} />
          </div>
          {drops && <label className="maintenance-check"><input type="checkbox" checked={lower} onChange={event => { setLower(event.target.checked); changed() }} />Der Zähler wurde getauscht oder der letzte Stand war falsch.</label>}
          {save.error && <p className="module-alert" role="alert">{wireError(save.error)}</p>}
          <div className="module-actions"><button type="submit" className="btn btn--secondary" disabled={save.isPending || !value.trim() || drops && !lower}>{save.isPending ? 'Wird gespeichert…' : 'Stand speichern'}</button></div>
        </form>
      )}
      {shown.length > 0 && (
        <ul className="module-history">
          {shown.map(reading => (
            <li key={reading.id}>
              <strong>{READING_KINDS[reading.kind]}: {formatReading(reading.value, reading.kind)}</strong>
              <span>{[READING_MOMENTS[reading.moment], formatDateTime(reading.recorded_at), reading.note].filter(Boolean).join(' · ')}</span>
            </li>
          ))}
        </ul>
      )}
      {readings.length > shown.length && <div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" onClick={() => setAll(true)}>Alle Stände zeigen</button></div>}
    </section>
  )
}
