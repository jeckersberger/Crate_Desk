import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { lockLabel, maintenanceApi } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import type { EquipmentLock } from '../../types/maintenance'
import { HoldQuantityField, useHoldQuantity } from './HoldQuantityField'
import { Alert, QueryNotice } from './maintenanceViews'
import { useReleaseHold, useSave } from './useMaintenance'

function LockEntry({ lock, busy }: { lock: EquipmentLock; busy: boolean }) {
  const { manage } = usePermissions()
  const hold = useHoldQuantity(lock.equipment_id, lock.active ? lock.quantity : 0)
  const set = useSave((quantity: number | undefined) => maintenanceApi.setHold(lock, quantity), 'Verleihsperre gespeichert')
  const release = useReleaseHold()
  const waiting = busy || set.isPending || release.isPending
  const amount = hold.total > 1 ? `${lock.quantity} von ${hold.total} Stück gesperrt` : 'Für den Verleih gesperrt'
  return (
    <section aria-label={lockLabel(lock)}>
      <h3>{lockLabel(lock)}</h3>
      {lock.detail && <p className="module-text">{lock.detail}</p>}
      {lock.needed && !lock.active && <Alert>Noch nicht gesperrt. Das Inventar lässt den Verleih noch zu.</Alert>}
      {lock.active && <p>{amount}{lock.needed ? '.' : lock.saved ? '. Der Grund ist entfallen, die Sperre kann aufgehoben werden.' : '. Dazu ist kein Vorgang gespeichert, die Sperre kann aufgehoben werden.'}</p>}
      {set.error || release.error ? <Alert>{wireError(set.error ?? release.error)}</Alert> : null}
      {manage && lock.needed && <HoldQuantityField hold={hold} />}
      {manage && (
        <div className="module-actions">
          {lock.needed && !lock.active && <button type="button" className="btn btn--danger" disabled={waiting || !!hold.error} onClick={() => set.mutate(hold.quantity)}>Für Verleih sperren</button>}
          {lock.needed && lock.active && hold.choice && <button type="button" className="btn btn--secondary" disabled={waiting || !!hold.error || hold.quantity === lock.quantity} onClick={() => set.mutate(hold.quantity)}>Menge ändern</button>}
          {!lock.needed && lock.active && <button type="button" className="btn btn--primary" disabled={waiting} onClick={() => release.mutate(lock)}>Sperre aufheben</button>}
        </div>
      )}
    </section>
  )
}

/** Sperrgründe eines Geräts im Vergleich mit den tatsächlichen Sperren im Inventar. */
export function EquipmentLockPanel({ equipmentId }: { equipmentId: string }) {
  const locks = useQuery({ queryKey: ['maintenance', 'holds', equipmentId], queryFn: () => maintenanceApi.listHolds(equipmentId), retry: false, staleTime: 0 })
  return (
    <section className="module-card" aria-label="Verleihsperre">
      <h2>Verleihsperre</h2>
      <QueryNotice query={locks} what="Verleihsperren" />
      {!locks.error && locks.data?.length === 0 && <p className="module-hint">Aus Werkstatt und E-Check besteht keine Verleihsperre.</p>}
      {!locks.error && locks.data?.map(lock => <LockEntry key={lock.reference_id} lock={lock} busy={locks.isFetching} />)}
      <p><Link to={`/equipment/${equipmentId}`}>Bestand beim Gerät öffnen</Link></p>
    </section>
  )
}
