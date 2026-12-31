import { useQuery } from '@tanstack/react-query'
import { projectsByStatus } from '../../../services/overview'
import type { ProjectStatus } from '../../../types/project'
import { WidgetData } from '../WidgetData'

const COLORS: Record<ProjectStatus, string> = {
  inquiry: '#9ca3af', offer_sent: '#3b82f6', confirmed: '#8b5cf6', in_preparation: '#f59e0b', active: '#10b981',
  completed: '#06b6d4', invoiced: '#6b7280', archived: '#4b5563', cancelled: '#ef4444',
}
const RADIUS = 50
const LENGTH = 2 * Math.PI * RADIUS

export function ProjectStatusWidget() {
  const query = useQuery({ queryKey: ['overview', 'project-status'], queryFn: projectsByStatus, staleTime: 5 * 60_000 })
  return (
    <WidgetData query={query} failed="Projektstatus konnte nicht geladen werden" empty={rows => rows.every(row => row.count === 0) && 'Noch keine Projekte vorhanden.'}>
      {data => {
        const rows = data.filter(row => row.count > 0)
        const total = rows.reduce((sum, row) => sum + row.count, 0)
        const before = (index: number) => rows.slice(0, index).reduce((sum, row) => sum + row.count, 0) / total * LENGTH
        return (
          <div className="project-status-widget">
            <div className="project-status-widget__chart">
              <svg viewBox="0 0 120 120" className="project-status-widget__donut" role="img" aria-label={`${total} Projekte`}>
                {rows.map((row, index) => {
                  const dash = row.count / total * LENGTH
                  return <circle key={row.status} cx="60" cy="60" r={RADIUS} fill="none" stroke={COLORS[row.status]} strokeWidth="12" strokeDasharray={`${dash} ${LENGTH - dash}`} strokeDashoffset={-before(index)} transform="rotate(-90 60 60)" />
                })}
                <text x="60" y="56" textAnchor="middle" fill="var(--color-text-primary)" fontSize="20" fontWeight="700">{total}</text>
                <text x="60" y="72" textAnchor="middle" fill="var(--color-text-muted)" fontSize="10">Projekte</text>
              </svg>
            </div>
            <div className="project-status-widget__legend">
              {rows.map(row => (
                <div key={row.status} className="project-status-widget__legend-item">
                  <span className="project-status-widget__legend-dot" style={{ background: COLORS[row.status] }} />
                  <span className="project-status-widget__legend-label">{row.label}</span>
                  <span className="project-status-widget__legend-count">{row.count}</span>
                </div>
              ))}
            </div>
          </div>
        )
      }}
    </WidgetData>
  )
}
