import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { lockAll, lockLabel } from '../../services/maintenance'
import { usePermissions } from '../../services/roles'
import type { EquipmentLock } from '../../types/maintenance'
import { EquipmentLockPanel } from './EquipmentLockPanel'
import { Alert, Card, QueryNotice } from './maintenanceViews'
import { useDashboard, useEquipment, useReleaseHold, useSave } from './useMaintenance'

function LockState({ lock }: { lock: EquipmentLock }) {
  if (!lock.active) return <StatusBadge status="overdue" label="Noch nicht gesperrt" size="sm" />
  if (!lock.saved) return <StatusBadge status="pending" label="Kein Vorgang gespeichert" size="sm" />
  if (!lock.needed) return <StatusBadge status="pending" label="Grund entfallen" size="sm" />
  return <StatusBadge status="in_maintenance" label={lock.quantity > 1 ? `${lock.quantity} Stück gesperrt` : 'Gesperrt'} size="sm" />
}

function LockTable({ locks, name, onOpen }: { locks: EquipmentLock[]; name: (id: string) => string; onOpen: (equipmentId: string) => void }) {
  const { manage } = usePermissions()
  const release = useReleaseHold()
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Gerät</th><th>Grund</th><th>Verleihsperre</th><th>Aktion</th></tr></thead>
        <tbody>
          {locks.map(lock => (
            <tr key={lock.reference_id}>
              <td><Link to={`/equipment/${lock.equipment_id}`}>{name(lock.equipment_id)}</Link></td>
              <td>{lock.reason === 'open_repair' && lock.saved ? <Link to={`/maintenance/tasks/${lock.reference_id}`}>{lockLabel(lock)}</Link> : lockLabel(lock)}</td>
              <td><LockState lock={lock} /></td>
              <td>
                <button type="button" className="btn btn--sm btn--secondary" onClick={() => onOpen(lock.equipment_id)}>Sperre prüfen</button>{' '}
                {manage && lock.active && !lock.needed && <button type="button" className="btn btn--sm btn--primary" disabled={release.isPending} onClick={() => release.mutate(lock)}>Sperre aufheben</button>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** Geräte mit offener Reparatur oder nicht bestandenem E-Check samt Verleihsperre. */
export function LockList() {
  const { manage } = usePermissions()
  const dashboard = useDashboard()
  const locks = dashboard.data?.locks ?? []
  const missing = locks.filter(lock => lock.needed && !lock.active)
  const active = locks.filter(lock => lock.active)
  const equipment = useEquipment(locks.map(lock => lock.equipment_id))
  const [open, setOpen] = useState('')
  const [asking, setAsking] = useState(false)
  const all = useSave(lockAll, result => result.failed.length ? undefined : 'Alle Geräte gesperrt')
  const failures = all.data?.failed ?? []

  return (
    <>
      <QueryNotice query={dashboard} what="Verleihsperren" />
      {dashboard.data && !dashboard.data.locks_verified && <Alert>Das Inventar ist gerade nicht erreichbar. Gezeigt wird der zuletzt bekannte Stand der Verleihsperren.</Alert>}
      {failures.length > 0 && (
        <Alert>
          {all.data?.locked} gesperrt, {failures.length} nicht gesperrt:
          <ul>{failures.map(({ lock, message }) => <li key={lock.reference_id}>{equipment.name(lock.equipment_id)}: {message}</li>)}</ul>
        </Alert>
      )}
      {missing.length > 0 && (
        <Card title="Noch nicht gesperrt" actions={manage && <button type="button" className="btn btn--danger" disabled={all.isPending || dashboard.isFetching} onClick={() => setAsking(true)}>{all.isPending ? 'Wird gesperrt…' : 'Alle sperren'}</button>}>
          <p className="module-hint">Diese Geräte haben eine offene Reparatur oder einen nicht bestandenen E-Check, lassen sich aber noch verleihen.</p>
          <LockTable locks={missing} name={equipment.name} onOpen={setOpen} />
        </Card>
      )}
      {active.length > 0 && <Card title="Für den Verleih gesperrt"><LockTable locks={active} name={equipment.name} onOpen={setOpen} /></Card>}
      <ConfirmationDialog isOpen={asking} title="Alle sperren?" confirmLabel="Jetzt sperren" danger onClose={() => setAsking(false)} onConfirm={() => { setAsking(false); all.mutate(missing) }}>
        <p>{missing.length === 1 ? 'Ein Gerät wird für den Verleih gesperrt.' : `${missing.length} Vorgänge sperren das jeweilige Gerät für den Verleih.`} Bei Mengenartikeln betrifft das den ganzen Bestand. Einzelne Stücke sperren Sie über „Sperre prüfen“.</p>
      </ConfirmationDialog>
      <Modal isOpen={!!open} onClose={() => setOpen('')} title={open ? equipment.name(open) : ''}>
        {open && <EquipmentLockPanel equipmentId={open} />}
      </Modal>
    </>
  )
}
