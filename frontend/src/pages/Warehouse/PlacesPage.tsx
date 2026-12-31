import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Warehouse as WarehouseIcon } from 'lucide-react'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonCard } from '../../components/Skeleton/SkeletonLoader'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { warehousePlaces } from '../../services/warehousePlaces'
import { useAuthStore } from '../../stores/authStore'
import { DeactivateDialog, PlaceDialog, RackDialog, ZoneDialog } from './PlaceDialogs'
import { usePlaceChange } from './usePlaceChange'
import { PlaceList, WarehouseCard, type PlaceTask } from './WarehouseCard'
import { WarehouseDialog } from './WarehouseDialog'
import '../../styles/modulePage.scss'
import './Places.scss'

/** Alle Lager mit Zonen, Regalen und Plätzen. */
export default function PlacesPage() {
  const session = useAuthStore(state => state.sessionId), { manage } = usePermissions()
  const [task, setTask] = useState<PlaceTask | null>(null), [inactive, setInactive] = useState(false)
  const query = useQuery({ queryKey: ['warehouse-tree', session], queryFn: warehousePlaces.tree })
  const reopen = usePlaceChange(() => undefined), close = () => setTask(null)
  const start = (next: PlaceTask) => {
    if (next.type !== 'reopen') return setTask(next)
    const { target } = next
    if ('warehouse' in target) reopen.save('Lager wieder aktiviert', () => warehousePlaces.setWarehouseActive(target.warehouse.id, true))
    else reopen.save('Lagerplatz wieder aktiviert', () => warehousePlaces.setPlaceActive(target.place.id, true))
  }

  if (query.isPending) return <SkeletonCard count={2} />
  if (query.error) return <ErrorState title="Lagerorte konnten nicht geladen werden" description={wireError(query.error)} onRetry={() => void query.refetch()} />

  const all = query.data
  const hidden = all.warehouses.filter(row => !row.is_active).length + all.places.filter(row => !row.is_active && (row.warehouse_active || !row.warehouse_id)).length
  const tree = inactive ? all : { ...all, places: all.places.filter(row => row.is_active) }
  const warehouses = all.warehouses.filter(row => inactive || row.is_active).sort((a, b) => Number(b.is_active) - Number(a.is_active) || a.kind.localeCompare(b.kind) * -1 || a.name.localeCompare(b.name, 'de'))
  const loose = tree.places.filter(row => !row.warehouse_id)
  return (
    <div className="module-ui">
      <div className="module-head">
        <div>
          <h1>Lagerorte</h1>
          <p className="module-hint">Hauptlager und Außenlager mit ihren Zonen, Regalen und Plätzen.</p>
        </div>
        {manage && <button type="button" className="btn btn--primary" onClick={() => setTask({ type: 'warehouse' })}>Lager anlegen</button>}
      </div>
      {reopen.problem && <div className="module-alert" role="alert">{reopen.problem}</div>}
      {hidden > 0 && <label className="place-toggle"><input type="checkbox" checked={inactive} onChange={event => setInactive(event.target.checked)} /> Auch deaktivierte zeigen ({hidden})</label>}
      {!all.warehouses.length && !loose.length && <EmptyState icon={WarehouseIcon} title="Noch kein Lager angelegt" description={manage ? 'Legen Sie zuerst Ihr Hauptlager an und danach die Plätze darin.' : 'Ein Administrator oder Manager kann Lager anlegen.'} />}
      {warehouses.map(warehouse => <WarehouseCard key={warehouse.id} warehouse={warehouse} tree={tree} manage={manage} start={start} />)}
      {loose.length > 0 && <section className="module-card" aria-label="Plätze ohne Lager">
        <h2>Plätze ohne Lager</h2>
        <p className="module-hint">Diese Plätze gehören noch zu keinem Lager. {manage && 'Über „Bearbeiten“ ordnen Sie sie zu.'}</p>
        <PlaceList places={loose} manage={manage} start={start} />
      </section>}
      {task?.type === 'warehouse' && <WarehouseDialog warehouse={task.warehouse} first={!all.warehouses.length} onClose={close} />}
      {task?.type === 'zone' && <ZoneDialog warehouse={task.warehouse} zone={task.zone} onClose={close} />}
      {task?.type === 'rack' && <RackDialog zone={task.zone} rack={task.rack} onClose={close} />}
      {task?.type === 'place' && <PlaceDialog tree={{ ...all, warehouses: all.warehouses.filter(row => row.is_active || row.id === task.start.warehouse_id) }} place={task.place} start={{ warehouse_id: task.start.warehouse_id, zone_id: task.start.zone_id, rack_id: task.start.rack_id }} onClose={close} />}
      {task?.type === 'close' && <DeactivateDialog target={task.target} onClose={close} />}
    </div>
  )
}
