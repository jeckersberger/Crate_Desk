import { useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import type { ReadingKind } from '../../../config/industryProfiles'
import { conditionApi, formatReading, READING_KINDS, readingProblem, readingValue, type ReadingDevice } from '../../../services/condition'
import { wireError } from '../../../services/moduleWire'
import { usePermissions } from '../../../services/roles'
import '../../../styles/modulePage.scss'

const plain = (value: number | undefined) => value === undefined ? '' : value.toLocaleString('de-DE', { maximumFractionDigits: 1, useGrouping: false })

function ReadingRow({ projectId, device, kind, write }: { projectId: string; device: ReadingDevice; kind: ReadingKind; write: boolean }) {
  const client = useQueryClient(), operations = useRef<Partial<Record<'checkout' | 'checkin', string>>>({})
  const stored = (moment: 'checkout' | 'checkin') => device.readings.filter(reading => reading.kind === kind && reading.moment === moment)[0]?.value
  const issued = stored('checkout'), back = stored('checkin')
  const [draft, setDraft] = useState<{ checkout?: string; checkin?: string }>({})
  const [lower, setLower] = useState(false), [problem, setProblem] = useState('')
  const text = { checkout: draft.checkout ?? plain(issued), checkin: draft.checkin ?? plain(back) }
  const start = readingValue(text.checkout, kind), end = readingValue(text.checkin, kind)
  const reference = draft.checkin !== undefined && end !== null ? [end, start ?? device.last[kind]] : draft.checkout !== undefined && start !== null ? [start, device.last[kind]] : []
  const drops = kind !== 'fuel' && reference[0] !== undefined && reference[1] !== undefined && reference[0] < reference[1]
  const save = useMutation({
    mutationFn: async () => {
      for (const moment of ['checkout', 'checkin'] as const) {
        if (draft[moment] === undefined) continue
        const value = readingValue(text[moment], kind)
        if (value === null) throw new Error(readingProblem(kind))
        await conditionApi.addReading(device.equipment_id, { kind, value, moment, project_id: projectId, lower: drops && lower }, operations.current[moment] ||= crypto.randomUUID())
      }
    },
    onSuccess: async () => {
      operations.current = {}
      await Promise.all([['project-readings', projectId], ['readings', device.equipment_id]].map(queryKey => client.invalidateQueries({ queryKey })))
      setDraft({}); setLower(false)
    },
  })
  const change = (moment: 'checkout' | 'checkin', value: string) => { operations.current = {}; setProblem(''); save.reset(); setDraft(current => ({ ...current, [moment]: value })) }
  const submit = () => {
    if ((['checkout', 'checkin'] as const).some(moment => draft[moment] !== undefined && readingValue(text[moment], kind) === null)) return setProblem(readingProblem(kind))
    save.mutate()
  }
  const used = issued !== undefined && back !== undefined ? back - issued : null
  const missing = device.returned && back === undefined ? 'Stand bei Rückgabe fehlt' : device.checked_out && issued === undefined ? 'Stand bei Ausgabe fehlt' : ''
  const box = (moment: 'checkout' | 'checkin', label: string, disabled: boolean) => (
    <input className="form-input" style={{ minWidth: '7rem' }} inputMode="decimal" aria-label={`${label}, ${READING_KINDS[kind]}, ${device.name}`} value={text[moment]} disabled={!write || disabled || save.isPending} onChange={event => change(moment, event.target.value)} />
  )
  return (
    <tr>
      <td><Link to={`/equipment/${device.equipment_id}`}>{device.name}</Link><small>{READING_KINDS[kind]}{device.last[kind] !== undefined && `, zuvor ${formatReading(device.last[kind], kind)}`}</small></td>
      <td>{box('checkout', 'Stand bei Ausgabe', false)}</td>
      <td>{box('checkin', 'Stand bei Rückgabe', !device.checked_out)}</td>
      <td className="is-number">{used === null ? '—' : `${used > 0 && kind !== 'fuel' ? '+' : ''}${formatReading(used, kind)}`}</td>
      <td>
        {write && Object.keys(draft).length > 0 && <button type="button" className="btn btn--secondary btn--sm" disabled={save.isPending || drops && !lower} onClick={submit}>{save.isPending ? 'Speichert…' : 'Speichern'}</button>}
        {Object.keys(draft).length > 0 && drops && <label><input type="checkbox" checked={lower} onChange={event => { operations.current = {}; setLower(event.target.checked) }} /> Zähler getauscht oder letzter Stand falsch</label>}
        {!Object.keys(draft).length && missing && <small className="is-warning">{missing}</small>}
        {(problem || save.error) && <p role="alert">{problem || wireError(save.error)}</p>}
      </td>
    </tr>
  )
}

/** Zählerstände eines Projekts. Auch nach einer Buchung mit dem Handscanner lassen sie sich hier nachtragen. */
export function ProjectReadings({ projectId }: { projectId: string }) {
  const { write } = usePermissions()
  const devices = useQuery({ queryKey: ['project-readings', projectId], queryFn: () => conditionApi.projectReadings(projectId) })
  if (devices.error) return <div className="module-ui"><p className="module-alert" role="alert">{wireError(devices.error)}</p></div>
  if (!devices.data?.length) return null
  return (
    <section className="module-ui" aria-label="Zählerstände" style={{ marginTop: 'var(--spacing-6)' }}>
      <div><h3>Zählerstände</h3><p className="module-hint">Bei Ausgabe und Rückgabe ablesen. Der Unterschied zeigt, wie viel das Gerät in dieser Zeit gelaufen ist.</p></div>
      <div className="module-table-wrap"><table className="module-table">
        <thead><tr><th>Gerät</th><th>Bei Ausgabe</th><th>Bei Rückgabe</th><th className="is-number">Unterschied</th><th aria-label="Aktion"></th></tr></thead>
        <tbody>{devices.data.flatMap(device => device.kinds.map(kind => <ReadingRow key={`${device.equipment_id}-${kind}`} projectId={projectId} device={device} kind={kind} write={write} />))}</tbody>
      </table></div>
    </section>
  )
}
