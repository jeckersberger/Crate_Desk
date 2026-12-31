import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import axios from 'axios'
import { api } from '../../services/api'
import { record, count, unwrapStock } from '../../types/equipmentStock'
import { captureAuthSession } from '../../services/authSession'
import { uuid } from '../../services/locationStock'
import { rentalError } from '../../services/projectRental'
interface Legacy { id: string; status: string; notes: string; started_at: string }
export function LegacyCountHistory({ session }: { session: string }) {
  const [open, setOpen] = useState(false), [selected, setSelected] = useState('')
  const rows = useQuery({ queryKey: ['legacy-count-list', session], enabled: open, retry: false, queryFn: async () => {
    const scope = captureAuthSession(), rows: Legacy[] = []
    for (let page = 1; page <= 10000; page++) {
      const v: unknown = (await api.get('/api/v1/inventory-checks', { params: { page, per_page: 100 }, authSession: scope, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (value: unknown) => record(value) && !value.error ? { data: value.data, meta: value.meta } : value] })).data
      if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || v.meta.page !== page || !(count(v.meta.total) || v.meta.total === undefined && v.data.length === 0)) throw new Error('Altprotokolle konnten nicht vollständig geladen werden.')
      for (const row of v.data) { if (!record(row) || !uuid(row.id) || row.tenant_id !== scope.tenantId || typeof row.notes !== 'string' || typeof row.status !== 'string' || typeof row.started_at !== 'string') throw new Error('Ungültiges Altprotokoll.'); rows.push({ id: row.id, notes: row.notes, status: row.status, started_at: row.started_at }) }
      if (rows.length === (v.meta.total ?? 0)) return rows
      if (!v.data.length || rows.length > Number(v.meta.total)) throw new Error('Unvollständige Altprotokollliste.')
    }
    throw new Error('Altprotokollliste ist zu groß.')
  } })
  const detail = useQuery({ queryKey: ['legacy-count-detail', session, selected], enabled: !!selected, retry: false, queryFn: async () => {
    const scope = captureAuthSession(), data = unwrapStock((await api.get(`/api/v1/inventory-checks/${selected}`, { authSession: scope })).data)
    if (!record(data) || !record(data.check) || data.check.id !== selected || data.check.tenant_id !== scope.tenantId || !Array.isArray(data.items)) throw new Error('Altprotokoll konnte nicht geladen werden.')
    return data.items.map(row => { if (!record(row) || !uuid(row.id) || !uuid(row.equipment_id) || typeof row.found !== 'boolean' || typeof row.notes !== 'string') throw new Error('Ungültiger Protokolleintrag.'); return { id: row.id, equipment: row.equipment_id, found: row.found, notes: row.notes, scanned: typeof row.scanned_at === 'string' ? row.scanned_at : '' } })
  } })
  return <details className="countPanel countNoPrint" open={open} onToggle={e => setOpen(e.currentTarget.open)}><summary>Frühere Anwesenheitsprüfungen (Altprotokolle)</summary><p>Diese Protokolle dokumentieren frühere Anwesenheitsprüfungen. Sie sind kein Nachweis gezählter Mengen oder gebuchter Bestandskorrekturen.</p>{rows.isLoading && <p>Altprotokolle werden geladen…</p>}{rows.error && <p role="alert">{rentalError(rows.error)}</p>}{rows.data?.length === 0 && <p>Keine Altprotokolle vorhanden.</p>}{rows.data?.map(row => <p key={row.id}><button onClick={() => setSelected(row.id)}>{row.notes || row.id.slice(0, 8)}</button> · {new Date(row.started_at).toLocaleString('de-DE')} · gespeicherter Status: {row.status}</p>)}{detail.error && <p role="alert">{rentalError(detail.error)}</p>}{detail.data && <div className="countTable"><table><thead><tr><th>Equipmentkennung</th><th>Damals erfasst</th><th>Scanzeit</th><th>Notiz</th></tr></thead><tbody>{detail.data.map(row => <tr key={row.id}><td>{row.equipment}</td><td>{row.found ? 'Als vorhanden markiert' : 'Nicht als vorhanden markiert'}</td><td>{row.scanned ? new Date(row.scanned).toLocaleString('de-DE') : 'Nicht protokolliert'}</td><td>{row.notes}</td></tr>)}</tbody></table></div>}</details>
}
