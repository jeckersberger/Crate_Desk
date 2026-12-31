import { Input } from '../../../components/Form/Input'
import type { PickerItem } from '../../../components/SearchPicker/SearchPicker'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { projectReservations, reservationPeriod } from '../../../services/projectReservations'
import { projectRental, rentalError } from '../../../services/projectRental'
import { useAuthStore } from '../../../stores/authStore'
import type { Project } from '../../../types/project'
import { endBound, periodText, startBound } from '../../../utils/berlinTime'
import { EquipmentPicker } from './EquipmentPicker'
import { periodDraft, readPeriod, ReservationPeriodFields } from './ReservationPeriodFields'

const labels = { pending: 'Vorgemerkt', confirmed: 'Bestätigt', cancelled: 'Storniert' }

function ReservationEquipmentName({ id, scope }: { id: string; scope: string }) {
  const result = useQuery({ queryKey: ['reservation-equipment-name', scope, id],
    queryFn: () => projectRental.equipmentName(id), staleTime: 300_000 })
  if (result.data) return <>{result.data}</>
  if (result.error) return <span role="alert">Name konnte nicht geladen werden. <button className="btn btn--secondary"
    onClick={() => void result.refetch()}>Name erneut laden</button></span>
  return <>Equipment wird geladen…</>
}

export function ReservationPanel({ project }: { project: Project }) {
  const tenantId = useAuthStore(state => state.tenantId)
  const userId = useAuthStore(state => state.user?.id)
  // Remount local forms/messages when the account or project changes.
  return <ReservationForm key={`${tenantId}:${userId}:${project.id}`} project={project} scope={`${tenantId}:${userId}`} />
}

function ReservationForm({ project, scope }: { project: Project; scope: string }) {
  const queryClient = useQueryClient()
  const [chosen, setChosen] = useState<PickerItem | null>(null)
  const [quantity, setQuantity] = useState(1)
  // Vorgabe ist die Belegung des Projekts vom Aufbau bis zum Abbau.
  const planned = () => periodDraft(project.occupied_from ? startBound(project.occupied_from) : (project.setup_date || project.start_date || '').slice(0, 10),
    project.occupied_until ? endBound(project.occupied_until) : (project.teardown_date || project.end_date || '').slice(0, 10))
  const [period, setPeriod] = useState(planned)
  const [editing, setEditing] = useState<{ id: string; draft: ReturnType<typeof periodDraft> } | null>(null)
  const [showCreate, setShowCreate] = useState(false)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [success, setSuccess] = useState('')
  let pending = false
  let storageError = ''
  try { pending = !!projectReservations.pending(project.id) } catch (error) { storageError = rentalError(error) }
  const list = useQuery({ queryKey: ['project-reservations', scope, project.id], queryFn: () => projectReservations.list(project.id) })
  const disabled = busy || pending || !!storageError
  const edited = editing && list.data?.find(item => item.id === editing.id)

  async function run(action: () => Promise<void>) {
    if (busy) return false
    setBusy(true)
    setMessage('')
    setSuccess('')
    try {
      await action()
      setSuccess('Reservierungsänderung bestätigt.')
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['project-reservations', scope, project.id] }),
        queryClient.invalidateQueries({ queryKey: ['project-equipment', project.id] }),
        queryClient.invalidateQueries({ queryKey: ['rental-equipment'] }),
        queryClient.invalidateQueries({ queryKey: ['finance', 'project-rental', project.id] }),
      ])
      return true
    } catch (error) { setMessage(rentalError(error)); return false }
    finally { setBusy(false) }
  }

  return <section aria-label="Reservierungsplanung" style={{ marginTop: 28 }}>
    <div className="sectionHeader">
      <h3 className="sectionTitle">Vormerkungen und Reservierungen</h3>
      <button className="btn btn--secondary" disabled={disabled} onClick={() => setShowCreate(value => !value)}>Reservierung vormerken</button>
    </div>
    <p>Für Anfragen, die noch nicht sicher sind: Eine Vormerkung blockiert nichts. Erst beim Bestätigen wird geprüft, ob genug da ist, und fest reserviert.</p>
    {(message || storageError) && <p role="alert">{message || storageError}</p>}
    {success && <p role="status">{success}</p>}
    {pending && <div role="alert">
      <p>Eine Reservierungsänderung ist noch unbestätigt. Bitte dieselbe Änderung erneut senden.</p>
      <button className="btn btn--primary" disabled={busy} onClick={() => void run(() => projectReservations.retry(project.id))}>Reservierungsänderung erneut senden</button>
    </div>}
    {showCreate && <form className="formPanel" onSubmit={async event => {
      event.preventDefault()
      if (await run(() => { const { start, end } = readPeriod(period); return projectReservations.create(project.id, chosen?.id ?? '', quantity, start, end) })) { setShowCreate(false); setChosen(null); setQuantity(1) }
    }}>
      <fieldset disabled={disabled}>
        <legend>Neue Vormerkung</legend>
        <EquipmentPicker id="reservation-equipment" label="Reservierungs-Gerät" value={chosen} onChange={setChosen} />
        <Input label="Reservierungsmenge" required type="number" min={1} step={1} value={quantity} onChange={event => setQuantity(Number(event.target.value))} />
        <ReservationPeriodFields id="reservation" value={period} onChange={setPeriod} />
        <div className="formPanelActions">
        <button className="btn btn--primary" disabled={!chosen || !Number.isSafeInteger(quantity) || quantity < 1 || !period.start || !period.end || period.end < period.start}>Vormerkung speichern</button>
        <button type="button" className="btn btn--secondary" onClick={() => setShowCreate(false)}>Abbrechen</button>
        </div>
      </fieldset>
    </form>}
    {list.isLoading ? <p>Reservierungen werden geladen…</p> : list.error ? <p role="alert">{rentalError(list.error)}</p> :
      !list.data?.length ? <p>Keine Reservierungen vorhanden.</p> : <div style={{ overflowX: 'auto' }}>
        <table className="dataTable">
          <thead><tr><th>Equipment</th><th>Menge</th><th>Zeitraum</th><th>Status</th><th>Aktionen</th></tr></thead>
          <tbody>{list.data.map(item => <tr key={item.id}>
            <td><ReservationEquipmentName id={item.equipment_id} scope={scope} /></td><td>{item.quantity}</td>
            <td>{periodText(reservationPeriod(item).start, reservationPeriod(item).end)}</td>
            <td>{labels[item.status]}{item.reconciliation_required && <p>Abgleich erforderlich – Bestand noch nicht verbindlich bestätigt.</p>}</td>
            <td>
              {(item.status === 'pending' || item.reconciliation_required && item.status === 'confirmed') &&
                <button className="btn btn--primary" disabled={disabled} onClick={() => void run(() => projectReservations.status(item, 'confirmed'))}>
                  {item.reconciliation_required ? 'Abgleichen und bestätigen' : 'Reservierung bestätigen'}
                </button>}
              {item.status !== 'cancelled' && !item.reconciliation_required && <button className="btn btn--secondary" disabled={disabled}
                onClick={() => setEditing(editing?.id === item.id ? null : { id: item.id, draft: periodDraft(reservationPeriod(item).start, reservationPeriod(item).end) })}>Zeitraum ändern</button>}
              {item.status !== 'cancelled' && <button className="btn btn--secondary" disabled={disabled}
                onClick={() => void run(() => projectReservations.status(item, 'cancelled'))}>Reservierung stornieren</button>}
            </td>
          </tr>)}</tbody>
        </table>
      </div>}
    {edited && editing && <form className="formPanel" aria-label="Zeitraum ändern" onSubmit={async event => {
      event.preventDefault()
      if (await run(() => { const { start, end } = readPeriod(editing.draft); return projectReservations.period(edited, start, end) })) setEditing(null)
    }}>
      <fieldset disabled={disabled}>
        <legend>Eigener Zeitraum für <ReservationEquipmentName id={edited.equipment_id} scope={scope} /></legend>
        <ReservationPeriodFields id={`period-${edited.id}`} value={editing.draft} onChange={draft => setEditing({ id: edited.id, draft })} />
        <div className="formPanelActions">
          <button className="btn btn--primary" disabled={!editing.draft.start || !editing.draft.end}>Zeitraum speichern</button>
          <button type="button" className="btn btn--secondary" onClick={() => setEditing(null)}>Abbrechen</button>
        </div>
        <p>Weicht der Zeitraum vom Projekt ab, bleibt er bestehen, auch wenn sich später die Projektzeiten ändern.</p>
      </fieldset>
    </form>}
  </section>
}
