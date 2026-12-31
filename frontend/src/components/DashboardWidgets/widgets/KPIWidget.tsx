import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { countRunningProjects, equipmentByStatus } from '../../../services/overview'
import { invoicesApi } from '../../../services/invoices'
import { usePermissions } from '../../../services/roles'
import { useModuleVisible } from '../../../stores/moduleStore'
import { WidgetData } from '../WidgetData'

const stale = 5 * 60_000

export function KPIWidget() {
  const visible = useModuleVisible()
  const { manage } = usePermissions()
  const finance = visible('finance') && manage
  const equipment = useQuery({ queryKey: ['overview', 'equipment'], queryFn: equipmentByStatus, staleTime: stale })
  const projects = useQuery({ queryKey: ['overview', 'projects-running'], queryFn: countRunningProjects, staleTime: stale })
  const invoices = useQuery({ queryKey: ['finance', 'stats', 'overview'], queryFn: () => invoicesApi.stats(), staleTime: stale, enabled: finance })
  const tile = (title: string, tone: string, to: string, value: React.ReactNode) => (
    <Link to={to} className={`kpi-widget__card kpi-widget__card--${tone}`}>
      <div className="kpi-widget__card-top"><span className="kpi-widget__label">{title}</span></div>
      <div className="kpi-widget__value">{value}</div>
    </Link>
  )
  const number = (value: number) => value.toLocaleString('de-DE')

  return (
    <WidgetData query={equipment} failed="Bestand konnte nicht geladen werden">
      {rows => (
        <div className="kpi-widget">
          {tile('Geräte im Bestand', 'neutral', '/equipment', number(rows.reduce((sum, row) => sum + row.count, 0)))}
          {tile('Verfügbar', 'ready', '/equipment', number(rows.find(row => row.status === 'available')?.count ?? 0))}
          {tile('Laufende Projekte', 'active', '/projects', projects.isError ? 'Nicht geladen' : projects.data === undefined ? '…' : number(projects.data))}
          {finance && tile('Überfällige Rechnungen', 'warning', '/invoices', invoices.isError ? 'Nicht geladen' : invoices.data ? number(invoices.data.overdue_count) : '…')}
        </div>
      )}
    </WidgetData>
  )
}
