import { Wrench } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { PRIORITY_LABELS } from '../../../services/maintenance'
import { wireError } from '../../../services/moduleWire'
import type { TaskPriority } from '../../../types/maintenance'
import { DueDate } from '../../../pages/Maintenance/maintenanceViews'
import { useEquipment, useOpenTasks } from '../../../pages/Maintenance/useMaintenance'

const PRIORITY_COLORS: Record<TaskPriority, string> = { critical: '#ef4444', high: '#f59e0b', medium: '#3b82f6', low: '#6b7280' }
const hint = { color: 'var(--color-text-muted)', textAlign: 'center', padding: '1rem' } as const

export function UpcomingMaintenanceWidget() {
  const navigate = useNavigate()
  const tasks = useOpenTasks()
  const next = tasks.data?.slice(0, 5) ?? []
  const equipment = useEquipment(next.map(task => task.equipment_id))

  return (
    <div className="widget-list">
      {tasks.isLoading && <p role="status" style={hint}>Wird geladen…</p>}
      {tasks.error && (
        <div role="alert" style={hint}>
          <p>Wartungen konnten nicht geladen werden. {wireError(tasks.error)}</p>
          <button type="button" className="widget-link" onClick={() => void tasks.refetch()}>Erneut laden</button>
        </div>
      )}
      {tasks.data && !next.length && <p style={hint}>Keine anstehenden Wartungen.</p>}
      {next.map(task => (
        <div key={task.id} className="widget-list__item">
          <Wrench size={18} aria-hidden="true" />
          <div className="widget-list__content">
            <p className="widget-list__title">{equipment.name(task.equipment_id)}</p>
            <button type="button" className="widget-link" onClick={() => navigate(`/maintenance/tasks/${task.id}`)}>{task.title}</button>
          </div>
          <div className="widget-list__right">
            <span className="widget-list__priority" style={{ color: PRIORITY_COLORS[task.priority] }}>{PRIORITY_LABELS[task.priority]}</span>
            <span className="widget-list__date"><DueDate task={task} /></span>
          </div>
        </div>
      ))}
      <button type="button" className="widget-link" onClick={() => navigate('/maintenance')}>Alle Wartungen</button>
    </div>
  )
}
