import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { formatMoney } from '../../../services/finance'
import { useModuleVisible } from '../../../stores/moduleStore'
import { TOUR_TYPE_LABELS } from '../../../types/transport'
import { Card, Loaded } from '../../Invoices/financeViews'
import { projectTours } from '../../Invoices/tripLines'
import { tourStatusLabel } from '../../../utils/statusLabels'
import { formatDateTime, formatKm } from '../../Transport/transportFormat'

/** Fahrten eines Projekts: was der Kunde bezahlt und was sie selbst kosten. */
export function ProjectTrips({ projectId }: { projectId: string }) {
  const visible = useModuleVisible()('team')
  const tours = useQuery({ queryKey: ['transport', 'project-tours', projectId], queryFn: () => projectTours(projectId), enabled: visible })
  if (!visible) return null
  return (
    <Card title="Fahrten">
      <Loaded query={tours} failed="Touren konnten nicht geladen werden">
        {data => data.length === 0 ? <p className="module-hint">Noch keine Tour zu diesem Projekt.</p> : <>
          <div className="module-table-wrap"><table className="module-table">
            <thead><tr><th>Tour</th><th>Status</th><th className="is-number">Strecke</th><th className="is-number">Preis für den Kunden</th><th className="is-number">Eigene Kosten</th></tr></thead>
            <tbody>{data.map(tour => <tr key={tour.id}>
              <td><Link to={`/transport/tours/${tour.id}`}>{TOUR_TYPE_LABELS[tour.type]} am {formatDateTime(tour.departure_at)}</Link></td>
              <td>{tourStatusLabel(tour.status)}</td>
              <td className="is-number">{tour.billed_km === null ? '—' : formatKm(tour.billed_km)}</td>
              <td className="is-number">{tour.charge_cents !== null ? formatMoney(tour.charge_cents) : tour.billable ? 'Nicht festgelegt' : 'Wird nicht berechnet'}</td>
              <td className="is-number">{formatMoney(tour.total_cost_cents)}</td>
            </tr>)}</tbody>
          </table></div>
          <p className="module-hint">Die eigenen Kosten zählen nicht zum Ergebnis oben, weil Tankbelege meist schon unter Ausgaben stehen.</p>
        </>}
      </Loaded>
    </Card>
  )
}
