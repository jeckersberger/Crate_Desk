import { useQuery } from '@tanstack/react-query'
import { equipmentByStatus } from '../../../services/overview'
import { equipmentStatusLabel } from '../../../utils/statusLabels'
import { WidgetData } from '../WidgetData'

export function EquipmentUtilizationWidget() {
  const query = useQuery({ queryKey: ['overview', 'equipment'], queryFn: equipmentByStatus, staleTime: 5 * 60_000 })
  return (
    <WidgetData query={query} failed="Bestand konnte nicht geladen werden" empty={rows => rows.every(row => row.count === 0) && 'Noch kein Equipment angelegt.'}>
      {rows => {
        const total = rows.reduce((sum, row) => sum + row.count, 0)
        const out = rows.filter(row => row.status === 'checked_out' || row.status === 'in_transit').reduce((sum, row) => sum + row.count, 0)
        const percent = (count: number) => Math.round((count / total) * 100)
        return (
          <div className="utilization-widget">
            <div className="utilization-widget__stats">
              <div className="utilization-widget__stat"><span className="utilization-widget__stat-value">{percent(out)} %</span><span className="utilization-widget__stat-label">derzeit außer Haus</span></div>
              <div className="utilization-widget__stat"><span className="utilization-widget__stat-value">{out} von {total}</span><span className="utilization-widget__stat-label">Geräte und Posten</span></div>
            </div>
            <div className="utilization-widget__categories">
              {rows.filter(row => row.count > 0).map(row => (
                <div key={row.status} className="utilization-widget__cat">
                  <div className="utilization-widget__cat-header"><span className="utilization-widget__cat-name">{equipmentStatusLabel(row.status)}</span><span className="utilization-widget__cat-pct">{row.count}</span></div>
                  <div className="utilization-widget__cat-bar"><div className="utilization-widget__cat-fill" style={{ width: `${percent(row.count)}%` }} /></div>
                </div>
              ))}
            </div>
          </div>
        )
      }}
    </WidgetData>
  )
}
