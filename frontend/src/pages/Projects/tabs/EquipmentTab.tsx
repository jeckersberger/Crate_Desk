import { Link } from 'react-router-dom'
import { useState } from 'react'
import { StockLocationSelect } from '../../Warehouse/StockLocationSelect'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { Project } from '../../../types/project'
import type { DamagedReturn } from '../../../services/damagedReturns'
import { DamageRepairOffers } from '../../Equipment/DamageRepairOffer'
import { Input } from '../../../components/Form/Input'
import { projectRental, rentalError, returnable, type ProjectAllocation } from '../../../services/projectRental'
import type { PickerItem } from '../../../components/SearchPicker/SearchPicker'
import { AccessoryOffer, allocateAccessories, useAccessoryOffer } from './AccessoryOffer'
import { spanText, startText } from '../../../utils/berlinTime'
import { EquipmentPicker } from './EquipmentPicker'
import { PackingListTab } from './PackingListTab'
import { ProjectReadings } from './ProjectReadings'
import { ProjectSubRentals } from './ProjectSubRentals'
import { ReservationPanel } from './ReservationPanel'
import '../ProjectDetail.scss'

const labels: Record<string, string> = {
  planned: 'Geplant', checked_out: 'Ausgegeben', partial_return: 'Teilweise zurück',
  returned: 'Zurückgegeben', released: 'Freigegeben',
}
type Movement = 'checkout' | 'checkin'
type Disposition = 'serviceable' | 'damaged'
const sourceLabel = (item: ProjectAllocation) => item.source_kind === 'reservation' ? 'Reservierung' :
  item.source_kind === 'packlist' ? 'Packliste' : item.source_kind && item.source_kind !== 'manual' ? item.source_kind : 'Direkt zugewiesen'
const period = ({ allocated_from: from, allocated_until: until }: ProjectAllocation) => !from ? '' : until ? spanText(from, until) : `ab ${startText(from)}`

function EquipmentName({ id }: { id: string }) {
  const result = useQuery({ queryKey: ['equipment-name', id], queryFn: () => projectRental.equipmentName(id), staleTime: 300_000 })
  return <strong title={result.error ? rentalError(result.error) : undefined}>{result.data || (result.error ? 'Unbekanntes Gerät' : '…')}</strong>
}

function AllocationRow({ item, allocations, disabled, onMove, onRelease }: {
  item: ProjectAllocation
  allocations: ProjectAllocation[]
  disabled: boolean
  onMove: (item: ProjectAllocation, action: Movement, quantity: number, disposition: Disposition, notes: string, location: string) => Promise<boolean>
  onRelease: (item: ProjectAllocation) => void
}) {
  const [action, setAction] = useState<Movement | null>(null)
  const [quantity, setQuantity] = useState(1)
  const [disposition, setDisposition] = useState<Disposition>('serviceable')
  const [notes, setNotes] = useState('')
  const [location, setLocation] = useState('')
  const [selectedId, setSelectedId] = useState(item.id)
  const selected = allocations.find(allocation => allocation.id === selectedId) || item
  const unissued = item.quantity - item.checked_out
  const maximum = action === 'checkin' ? returnable(selected) : selected.quantity - selected.checked_out
  const begin = (kind: Movement) => {
    setAction(kind)
    setSelectedId(item.id)
    setQuantity(kind === 'checkin' ? item.consumed ? 1 : item.outstanding : unissued)
    setDisposition('serviceable')
    setNotes('')
    setLocation('')
  }
  return <tr>
    <td><EquipmentName id={item.equipment_id} /><br /><small>{item.consumed && item.status === 'returned' ? 'Verbraucht' : labels[item.status] || item.status}</small>
      <br /><small>{[sourceLabel(item), period(item)].filter(Boolean).join(' · ')}</small></td>
    <td>{item.quantity}</td><td>{item.checked_out}</td>
    <td>{item.returned - (item.consumed ?? 0)}{!!item.consumed && <><br /><small>{item.consumed} verbraucht</small></>}</td><td>{item.returned_damaged}</td><td><strong>{item.outstanding}</strong></td>
    <td>
      {action ? <form className="bookingForm" onSubmit={async event => {
        event.preventDefault()
        if (await onMove(selected, action, quantity, disposition, notes, location)) setAction(null)
      }}>
        <fieldset disabled={disabled}>
          <label>Zuweisung für Buchung <select aria-label="Zuweisung für Buchung" value={selectedId} onChange={event => {
            setSelectedId(event.target.value)
            setQuantity(1)
          }}>
            {allocations.filter(allocation => allocation.equipment_id === item.equipment_id &&
              (action === 'checkin' ? returnable(allocation) > 0 : allocation.quantity > allocation.checked_out)).map(allocation =>
              <option key={allocation.id} value={allocation.id}>{[sourceLabel(allocation), `${allocation.quantity} Stück`, period(allocation)].filter(Boolean).join(' · ')}</option>)}
          </select></label>
          <label>{action === 'checkin' ? 'Menge zurück' : 'Menge ausgeben'}
            <input aria-label="Buchungsmenge" type="number" min={1} max={maximum} step={1}
              required value={quantity} onChange={event => setQuantity(Number(event.target.value))} />
          </label>
          <StockLocationSelect equipmentId={item.equipment_id} kind={action} value={location} onChange={setLocation} />
          {action === 'checkin' && <>
            <label>Zustand <select aria-label="Rückgabezustand" value={disposition}
              onChange={event => setDisposition(event.target.value === 'damaged' ? 'damaged' : 'serviceable')}>
              <option value="serviceable">OK – wieder verfügbar</option>
              <option value="damaged">Beschädigt / defekt – gesperrt</option>
            </select></label>
            <label>Notiz <input aria-label="Rückgabenotiz" value={notes} onChange={event => setNotes(event.target.value)} /></label>
          </>}
          <button className="btn btn--primary" type="submit" disabled={!location || !Number.isInteger(quantity) || quantity < 1 || quantity > maximum}>
            {action === 'checkin' ? 'Rückgabe buchen' : 'Ausgabe buchen'}
          </button>
          <button className="btn btn--secondary" type="button" onClick={() => setAction(null)}>Abbrechen</button>
        </fieldset>
      </form> : <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        {unissued > 0 && <button className="btn btn--secondary" disabled={disabled} onClick={() => begin('checkout')}>Ausgeben</button>}
        {returnable(item) > 0 && <button className="btn btn--primary" disabled={disabled} onClick={() => begin('checkin')}>{item.consumed ? 'Rest zurücklegen' : 'Rücknahme'}</button>}
        {item.outstanding === 0 && (!item.source_kind || item.source_kind === 'manual') && <button className="btn btn--secondary" disabled={disabled} onClick={() => onRelease(item)}>Zuweisung entfernen</button>}
        {item.source_kind === 'reservation' && <small>Änderungen über die Reservierungsplanung.</small>}
      </div>}
    </td>
  </tr>
}

export function EquipmentTab({ project }: { project: Project }) {
  const queryClient = useQueryClient()
  const [showPackingList, setShowPackingList] = useState(false)
  const [showAdd, setShowAdd] = useState(false)
  const [chosen, setChosen] = useState<PickerItem | null>(null)
  const [quantity, setQuantity] = useState(1)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [success, setSuccess] = useState('')
  const [damages, setDamages] = useState<DamagedReturn[]>([])
  let hasPending = false
  let pendingError = ''
  try { hasPending = projectRental.pending(project.id) !== null } catch (error) { pendingError = rentalError(error) }
  const allocations = useQuery({ queryKey: ['project-equipment', project.id], queryFn: () => projectRental.list(project.id) })
  const items = allocations.data || []
  const assigned = items.find(item => item.equipment_id === chosen?.id && (!item.source_kind || item.source_kind === 'manual') && item.status !== 'released')
  // Zubehör braucht nur, was neu dazukommt.
  const offer = useAccessoryOffer(chosen?.id, quantity - (assigned?.quantity ?? 0))
  const [accessoryProblems, setAccessoryProblems] = useState<string[]>([])
  const outstanding = items.reduce((sum, item) => sum + item.outstanding, 0)
  const damaged = items.reduce((sum, item) => sum + item.returned_damaged, 0)
  const disabled = busy || hasPending || !!pendingError

  async function run(operation: () => Promise<DamagedReturn | null | void>, done = 'Buchung bestätigt.'): Promise<boolean> {
    if (busy) return false
    setBusy(true)
    setMessage('')
    setSuccess('')
    try {
      const damage = await operation()
      if (damage) setDamages(known => [...known, damage])
      setSuccess(done)
      await queryClient.invalidateQueries({ queryKey: ['project-equipment', project.id] })
      await queryClient.invalidateQueries({ queryKey: ['equipment'] })
      await Promise.all([['rental-equipment'], ['finance', 'project-rental', project.id], ['project-readings', project.id], ['equipment-cleaning']].map(queryKey => queryClient.invalidateQueries({ queryKey })))
      return true
    } catch (error) {
      setMessage(rentalError(error))
      return false
    } finally { setBusy(false) }
  }

  return <div>
    <div className={showPackingList ? 'packingBackbar' : 'sectionHeader'}>
      {!showPackingList && <h3 className="sectionTitle">{'Equipment (' + items.length + ')'}</h3>}
      <div style={{ display: 'flex', gap: 8 }}><Link className="btn btn--secondary" to={`/warehouse/flightcases/dispatches?project=${project.id}`}>Case-Ausgaben</Link>
        <button className="btn btn--secondary" onClick={() => setShowPackingList(value => !value)}>
          {showPackingList ? 'Zur Equipment-Ansicht' : 'Packliste öffnen'}
        </button>
        {!showPackingList && <button className="btn btn--primary" disabled={disabled} onClick={() => setShowAdd(value => !value)}>
          Equipment zuweisen
        </button>}
      </div>
    </div>
    {(message || pendingError) && <p role="alert">{message || pendingError}</p>}
    {success && <p role="status">{success}</p>}
    {accessoryProblems.length > 0 && <ul role="alert" className="accessory-problems">{accessoryProblems.map(problem => <li key={problem}>{problem}</li>)}</ul>}
    {hasPending && <div role="alert">
      <p>Eine Buchung ist noch unbestätigt. Senden Sie dieselbe Buchung erneut, um das Ergebnis zu prüfen.</p>
      <button className="btn btn--primary" disabled={busy} onClick={() => void run(() => projectRental.retry(project.id))}>Unbestätigte Buchung erneut senden</button>
    </div>}
    <DamageRepairOffers damages={damages} />
    {showPackingList ? <PackingListTab project={project} onPlanNeeded={() => {
      setShowPackingList(false)
      setTimeout(() => document.querySelector('[aria-label="Reservierungsplanung"]')?.scrollIntoView({ behavior: 'smooth' }), 0)
    }} /> : <>
      {items.length > 0 && <p>{outstanding} noch ausstehend · {damaged} beschädigt zurückgegeben</p>}
      {showAdd && <form className="formPanel" onSubmit={async event => {
        event.preventDefault()
        setAccessoryProblems([])
        if (chosen && await run(async () => {
          await projectRental.allocate(project, chosen.id, quantity)
          setAccessoryProblems(await allocateAccessories(project, offer.selected, items))
        }, `${quantity} × ${chosen.name} zugewiesen.`)) {
          offer.reset()
          setChosen(null)
          setQuantity(1)
        } else if (offer.selected.length && projectRental.pending(project.id)) {
          setAccessoryProblems([`Zubehör noch nicht zugewiesen: ${offer.selected.map(row => row.name).join(', ')}. Bitte danach einzeln zuweisen.`])
        }
      }}>
        <fieldset disabled={disabled}>
          <legend>Equipment zuweisen</legend>
          <EquipmentPicker id="assign-equipment" label="Gerät" value={chosen} onChange={item => {
            setChosen(item)
            setQuantity(items.find(row => row.equipment_id === item?.id && (!row.source_kind || row.source_kind === 'manual') && row.status !== 'released')?.quantity ?? 1)
          }} />
          <Input id="assign-quantity" label="Menge" type="number" min={1} step={1} required value={quantity} onChange={event => setQuantity(Number(event.target.value))}
            helperText={assigned ? `Bisher ${assigned.quantity} zugewiesen; die neue Menge ersetzt diesen Wert.` : undefined} />
          <AccessoryOffer offer={offer} />
          <div className="formPanelActions">
            <button className="btn btn--primary" disabled={!chosen || !offer.ready || !Number.isInteger(quantity) || quantity < 1}>Zuweisen</button>
            <button className="btn btn--secondary" type="button" onClick={() => setShowAdd(false)}>Fertig</button>
          </div>
          <p>Die Geräte sind sofort fest für das Projekt eingeplant, vom Aufbau bis zum Abbau. Für unverbindliche Anfragen gibt es unten die Vormerkung.</p>
        </fieldset>
      </form>}
      {allocations.isLoading ? <p>Equipment wird geladen…</p> : allocations.error ? <p role="alert">{rentalError(allocations.error)}</p> :
        items.length === 0 ? <p>Kein Equipment zugewiesen.</p> : <div style={{ overflowX: 'auto' }}>
          <table className="dataTable">
            <thead><tr><th>Equipment</th><th>Geplant</th><th>Ausgegeben</th><th>Zurück OK</th><th>Zurück gesperrt</th><th>Ausstehend</th><th>Buchen</th></tr></thead>
            <tbody>{items.map(item => <AllocationRow key={item.id} item={item} allocations={items}
              disabled={disabled}
              onMove={(allocation, action, count, disposition, notes, location) => run(() => projectRental.move(project.id, allocation.equipment_id, action, count, disposition, notes, allocation.id, location === 'unassigned' ? null : location))}
              onRelease={allocation => void run(() => projectRental.release(project.id, allocation.id))} />)}</tbody>
          </table>
        </div>}
      <ProjectReadings projectId={project.id} />
      <ReservationPanel project={project} />
      <ProjectSubRentals project={project} />
    </>}
  </div>
}
