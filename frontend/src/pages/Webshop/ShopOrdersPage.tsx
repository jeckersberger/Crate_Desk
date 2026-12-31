import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { Select } from '../../components/Form/Select'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { formatMoney } from '../../services/finance'
import { formatDateTime } from '../../services/moduleWire'
import { SHOP_MODES } from '../../services/shop'
import { ORDER_STATES, shopStaffApi, shopStaffKey, type OrderState } from '../../services/shopStaff'
import { spanText } from '../../utils/berlinTime'
import { Loaded, Pager } from '../Invoices/financeViews'

const PER_PAGE = 25
const FILTERS = [{ value: 'open', label: 'Offen' }, { value: 'confirmed', label: 'Bestätigt' }, { value: 'rejected', label: 'Abgelehnt' }, { value: 'cancelled', label: 'Storniert' }, { value: 'all', label: 'Alle' }]
const looks: Record<OrderState, string> = { open: 'pending', quoted: 'sent', confirming: 'partial', confirmed: 'confirmed', rejected: 'rejected', cancelled: 'cancelled' }
export const OrderBadge = ({ status }: { status: OrderState }) => <StatusBadge status={looks[status]} label={ORDER_STATES[status]} />

export default function ShopOrdersPage() {
  const [params, setParams] = useSearchParams()
  const wanted = params.get('stand') ?? '', status = FILTERS.some(item => item.value === wanted) ? wanted : 'open', page = Math.max(Number(params.get('seite')) || 1, 1)
  const orders = useQuery({
    queryKey: [...shopStaffKey, 'orders', status, page], queryFn: () => shopStaffApi.orders(status === 'all' ? '' : status, page, PER_PAGE), placeholderData: keepPreviousData, staleTime: 15_000, refetchInterval: 60_000,
  })
  return <>
    <section className="module-filters" aria-label="Filter"><Select label="Stand" options={FILTERS} value={status} onChange={event => setParams({ stand: event.target.value })} /></section>
    <Loaded query={orders} failed="Bestellungen konnten nicht geladen werden">
      {data => data.items.length === 0 ? <p className="module-hint">{status === 'open' ? 'Keine offenen Bestellungen.' : 'Keine Bestellungen für diese Auswahl.'}</p> : <>
        <div className="module-table-wrap"><table className="module-table">
          <thead><tr><th>Bestellung</th><th>Zeitraum</th><th>Stand</th><th className="is-number">Gesamt</th><th>Eingang</th></tr></thead>
          <tbody>{data.items.map(order => <tr key={order.id}>
            <td><Link to={`/webshop/bestellungen/${order.id}`}>{order.number} · {order.company || order.name}</Link><small>{SHOP_MODES[order.mode]}{order.company && !order.anonymized_at && ` · ${order.name}`}</small></td>
            <td>{spanText(order.starts_at, order.ends_at)}</td>
            <td><OrderBadge status={order.status} /></td>
            <td className="is-number">{order.total_gross ? formatMoney(order.total_gross) : 'Preis offen'}</td>
            <td>{formatDateTime(order.created_at)}</td>
          </tr>)}</tbody>
        </table></div>
        <Pager page={page} perPage={PER_PAGE} total={data.total} onChange={next => setParams({ stand: status, seite: String(next) })} />
      </>}
    </Loaded>
  </>
}
