import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Modal } from '../../components/Modal/Modal'
import { maintenanceApi } from '../../services/maintenance'
import { formatDateTime } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import type { MaintenancePlan } from '../../types/maintenance'
import { Card, Facts, formatDay, PageHead, Pager, QueryNotice } from './maintenanceViews'
import { PlanForm } from './PlanForm'
import { TaskTable } from './TaskTable'
import { useEquipment, useSave } from './useMaintenance'
import '../../styles/modulePage.scss'
import './Maintenance.scss'

export default function MaintenancePlanDetailPage() {
  const { id = '' } = useParams()
  const { manage } = usePermissions()
  const [editing, setEditing] = useState(false)
  const [page, setPage] = useState(1)
  const query = useQuery({ queryKey: ['maintenance', 'plan', id], queryFn: () => maintenanceApi.getPlan(id), enabled: !!id, staleTime: 0 })
  const tasks = useQuery({ queryKey: ['maintenance', 'plan-tasks', id, page], queryFn: ({ signal }) => maintenanceApi.listPlanTasks(id, page, signal), enabled: !!id, placeholderData: keepPreviousData, staleTime: 0 })
  const plan = query.data
  const equipment = useEquipment(plan ? [plan.equipment_id] : [])
  const toggle = useSave((current: MaintenancePlan) => maintenanceApi.setPlanActive(current, !current.is_active), 'Wartungsplan gespeichert')

  return (
    <div className="module-ui">
      <PageHead title={plan?.name ?? 'Wartungsplan'} back={{ to: '/maintenance', label: 'Wartung' }}>
        {plan && manage && <>
          <button type="button" className="btn btn--secondary" onClick={() => setEditing(true)}>Bearbeiten</button>
          <button type="button" className="btn btn--secondary" disabled={toggle.isPending || (!plan.is_active && !plan.next_due_at)}
            title={!plan.is_active && !plan.next_due_at ? 'Bitte zuerst eine nächste Fälligkeit eintragen' : undefined} onClick={() => toggle.mutate(plan)}>
            {plan.is_active ? 'Deaktivieren' : 'Aktivieren'}
          </button>
        </>}
      </PageHead>
      <QueryNotice query={query} what="Plandaten" />
      {plan && (
        <Card title="Plan">
          <Facts rows={[
            ['Gerät', <Link to={`/equipment/${plan.equipment_id}`}>{equipment.name(plan.equipment_id)}</Link>], ['Status', plan.is_active ? 'Aktiv' : 'Inaktiv, erzeugt keine Aufgaben'],
            ['Intervall', `${plan.interval_days} Tage`], ['Nächste Fälligkeit', plan.next_due_at ? formatDay(plan.next_due_at) : 'Nicht festgelegt'],
            ['Zuletzt erledigt', plan.last_performed_at ? formatDateTime(plan.last_performed_at) : 'Noch nie'],
          ]} />
          {plan.notes && <p className="module-text">{plan.notes}</p>}
          {plan.checklist.length > 0 && <ol>{plan.checklist.map((step, index) => <li key={index}>{step}</li>)}</ol>}
        </Card>
      )}
      <Card title="Aufgaben aus diesem Plan">
        <QueryNotice query={tasks} what="Aufgaben" />
        {tasks.data && !tasks.data.items.length && <p className="module-hint">Noch keine Aufgabe erzeugt.</p>}
        {!!tasks.data?.items.length && <TaskTable tasks={tasks.data.items} name={equipment.name} />}
        {tasks.data && <Pager page={tasks.data} onChange={setPage} />}
      </Card>
      <Modal isOpen={editing} onClose={() => setEditing(false)} title="Wartungsplan bearbeiten" size="lg">
        <PlanForm plan={plan} onSaved={() => setEditing(false)} onCancel={() => setEditing(false)} />
      </Modal>
    </div>
  )
}
