import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Modal } from '../../components/Modal/Modal'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { today } from '../../services/maintenance'
import { usePermissions } from '../../services/roles'
import { formatDay, QueryNotice } from './maintenanceViews'
import { PlanForm } from './PlanForm'
import { useEquipment, usePlans } from './useMaintenance'

export function PlanSection() {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const plans = usePlans()
  const items = plans.data ?? []
  const equipment = useEquipment(items.map(plan => plan.equipment_id))
  const [creating, setCreating] = useState(false)
  return (
    <>
      {manage && <div className="module-actions"><button type="button" className="btn btn--primary" onClick={() => setCreating(true)}>Wartungsplan anlegen</button></div>}
      <QueryNotice query={plans} what="Wartungspläne" />
      {plans.data && !items.length && <p className="module-hint">Noch keine Wartungspläne. Ein Plan erzeugt zum Fälligkeitstag automatisch eine Aufgabe.</p>}
      {items.length > 0 && (
        <div className="module-table-wrap">
          <table className="module-table">
            <thead><tr><th>Plan</th><th>Gerät</th><th>Intervall</th><th>Nächste Fälligkeit</th><th>Status</th></tr></thead>
            <tbody>
              {items.map(plan => (
                <tr key={plan.id}>
                  <td><Link to={`/maintenance/plans/${plan.id}`}>{plan.name}</Link></td>
                  <td><Link to={`/equipment/${plan.equipment_id}`}>{equipment.name(plan.equipment_id)}</Link></td>
                  <td>{plan.interval_days} Tage</td>
                  <td className={plan.is_active && plan.next_due_at && plan.next_due_at < today() ? 'is-warning' : undefined}>{plan.next_due_at ? formatDay(plan.next_due_at) : 'Nicht festgelegt'}</td>
                  <td><StatusBadge status={plan.is_active ? 'done' : 'archived'} label={plan.is_active ? 'Aktiv' : 'Inaktiv'} size="sm" /></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Modal isOpen={creating} onClose={() => setCreating(false)} title="Wartungsplan anlegen" size="lg">
        <PlanForm onSaved={plan => navigate(`/maintenance/plans/${plan.id}`)} onCancel={() => setCreating(false)} />
      </Modal>
    </>
  )
}
