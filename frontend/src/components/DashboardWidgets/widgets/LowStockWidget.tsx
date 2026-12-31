import { PackageOpen } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { canMoveStock } from '../../../services/locationStock'
import { wireError } from '../../../services/moduleWire'
import { stockListService, type StockListItem } from '../../../services/stockList'
import { useAuthStore } from '../../../stores/authStore'

const hint = { color: 'var(--color-text-muted)', textAlign: 'center', padding: '1rem' } as const

/** Der Gesamtbestand kann reichen, während in einem einzelnen Lager zu wenig liegt. */
function shortage(item: StockListItem): string {
  if (item.in_stock < item.minimum_stock) return `${item.in_stock} von ${item.minimum_stock} ${item.unit}`
  const short = item.minimums.find(row => row.in_stock < row.minimum_stock)
  return short ? `${short.warehouse_name}: ${short.in_stock} von ${short.minimum_stock}` : `${item.in_stock} ${item.unit}`
}

export function LowStockWidget() {
  const session = useAuthStore(state => state.sessionId)
  const stock = useQuery({ queryKey: ['stock-list', session, 'widget'], queryFn: () => stockListService.list({ low: true, sort: 'status', page: 1, per_page: 5 }), staleTime: 0 })
  return (
    <div className="widget-list">
      {stock.isPending && <p role="status" style={hint}>Wird geladen…</p>}
      {stock.error && <div role="alert" style={hint}>
        <p>Der Bestand konnte nicht geladen werden. {wireError(stock.error)}</p>
        <button type="button" className="widget-link" onClick={() => void stock.refetch()}>Erneut laden</button>
      </div>}
      {stock.data?.total === 0 && <p style={hint}>Kein Artikel liegt unter seinem Mindestbestand.</p>}
      {stock.data?.rows.map(item => (
        <div key={item.id} className="widget-list__item">
          <PackageOpen size={18} aria-hidden="true" />
          <div className="widget-list__content">
            <p className="widget-list__title">{item.name}</p>
            {canMoveStock() && <Link className="widget-link" to={`/warehouse/bookings?equipment=${item.id}`}>Wareneingang buchen</Link>}
          </div>
          <div className="widget-list__right"><span className="widget-list__date">{shortage(item)}</span></div>
        </div>
      ))}
      {!!stock.data?.total && <Link className="widget-link" to="/warehouse?low=1">Alle {stock.data.total} zeigen</Link>}
    </div>
  )
}
