import { useId, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { canManageStock } from '../../services/equipmentStock'
import { maintenanceApi, PRIORITY_LABELS } from '../../services/maintenance'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { projectRental } from '../../services/projectRental'
import { DAMAGE_ORIGIN_LABELS, type DamagedReturn } from '../../services/damagedReturns'
import { useAuthStore } from '../../stores/authStore'
import type { TaskPriority } from '../../types/maintenance'
import { useSave } from '../Maintenance/useMaintenance'
import '../../styles/modulePage.scss'

const priorities = (Object.keys(PRIORITY_LABELS) as TaskPriority[]).map(value => ({ value, label: PRIORITY_LABELS[value] }))

function RepairForm({ damage, name, onSaved, onCancel }: { damage: DamagedReturn; name: string; onSaved: () => void; onCancel: () => void }) {
  const id = useId()
  const [title, setTitle] = useState(`${damage.origin === 'warehouse' ? 'Schaden im Lager' : 'Schaden bei Rücknahme'}: ${name}`.slice(0, 120))
  const [description, setDescription] = useState(damage.notes)
  const [priority, setPriority] = useState<TaskPriority>('medium')
  const [due, setDue] = useState('')
  const save = useSave(() => maintenanceApi.createTask({
    equipment_id: damage.equipment_id, task_type: 'repair', title, description, priority, due_date: due, assigned_to: '', checklist: [],
  }, { id: damage.id, hold_quantity: damage.quantity }), 'Werkstattauftrag angelegt', onSaved)

  return (
    <form onSubmit={event => { event.preventDefault(); save.mutate(undefined) }}>
      {save.error ? <p role="alert" className="module-alert">{wireError(save.error)}</p> : null}
      <div className="module-grid">
        <Input id={`${id}-title`} label="Titel" required maxLength={120} value={title} onChange={event => setTitle(event.target.value)} />
        <Select id={`${id}-priority`} label="Priorität" options={priorities} value={priority} onChange={event => setPriority(event.target.value as TaskPriority)} />
        <Input id={`${id}-due`} type="date" label="Fällig am" value={due} onChange={event => setDue(event.target.value)} />
      </div>
      <TextArea id={`${id}-description`} label="Schadensbeschreibung" required rows={3} value={description} onChange={event => setDescription(event.target.value)} />
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onCancel}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending || !title.trim() || !description.trim()}>{save.isPending ? 'Wird angelegt…' : 'Auftrag anlegen'}</button>
      </div>
    </form>
  )
}

function Offer({ damage, recorded }: { damage: DamagedReturn; recorded: boolean }) {
  const manager = canManageStock(useAuthStore(state => state.token))
  const [open, setOpen] = useState(false)
  const [created, setCreated] = useState(false)
  // Ein alter Beleg kann bereits einen Auftrag haben. Ohne Auftrag antwortet der Dienst mit 404.
  const existing = useQuery({ queryKey: ['maintenance', 'damage-task', damage.id], queryFn: () => maintenanceApi.getTask(damage.id), enabled: recorded && manager, retry: false })
  const loaded = useQuery({ queryKey: ['equipment-name', damage.equipment_id], queryFn: () => projectRental.equipmentName(damage.equipment_id), enabled: !damage.name, staleTime: 300_000 })
  const name = damage.name || loaded.data || (loaded.error ? `Gerät ${damage.equipment_id.slice(0, 8)}` : '')
  const done = created || !!existing.data

  return (
    <article className="module-card" aria-label={`Schaden ${name}`}>
      <p><strong>{name || 'Gerät wird geladen…'}</strong> · {damage.quantity} Stück {damage.origin === 'warehouse' ? 'als beschädigt gemeldet' : 'beschädigt zurückgenommen'} und gesperrt.</p>
      {damage.origin && damage.reported_at && (
        <p className="module-hint">
          {DAMAGE_ORIGIN_LABELS[damage.origin]}, {formatDateTime(damage.reported_at)}{damage.notes && `: ${damage.notes}`}
          {damage.project_id && <> · <Link to={`/projects/${damage.project_id}`}>Projekt öffnen</Link></>}
        </p>
      )}
      {done ? <p role="status">Werkstattauftrag ist angelegt. <Link to={`/maintenance/tasks/${damage.id}`}>Werkstattauftrag öffnen</Link></p>
        : !manager ? <p className="module-hint">Einen Werkstattauftrag können Verwaltung und Administration anlegen.</p>
          : open ? <RepairForm damage={damage} name={name} onSaved={() => setCreated(true)} onCancel={() => setOpen(false)} />
            : <div className="module-actions"><button type="button" className="btn btn--primary" disabled={!name || existing.isFetching} onClick={() => setOpen(true)}>Werkstattauftrag anlegen</button></div>}
    </article>
  )
}

/** Bietet nach einer Rücknahme mit Schaden den Werkstattauftrag an. */
export function DamageRepairOffers({ damages, recorded = false }: { damages: DamagedReturn[]; recorded?: boolean }) {
  if (!damages.length) return null
  return (
    <section className="module-ui" aria-label="Beschädigte Rücknahmen">
      {damages.map(damage => <Offer key={damage.id} damage={damage} recorded={recorded} />)}
    </section>
  )
}
