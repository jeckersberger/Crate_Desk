import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { stockListService, type StockMovement } from '../../services/stockList'
import { useAuthStore } from '../../stores/authStore'

const PAGE_SIZE = 10

function route({ from_place, to_place }: StockMovement): string {
  if (from_place && to_place) return `${from_place} → ${to_place}`
  return from_place ? `von ${from_place}` : to_place ? `nach ${to_place}` : ''
}
const stockChange = (row: StockMovement) => row.available_before === null || row.available_after === null || row.available_before === row.available_after
  ? '' : `im Lager ${row.available_before} → ${row.available_after}`

/** Alles, was den Bestand eines Artikels geändert hat, neueste Buchung zuerst. */
export function StockMovements({ equipmentId, name }: { equipmentId: string; name: string }) {
  const session = useAuthStore(state => state.sessionId)
  const [page, setPage] = useState(1)
  const names = useQuery({ queryKey: ['user-names', session], queryFn: stockListService.userNames, staleTime: 5 * 60_000, retry: false })
  const actor = (id: string | null) => names.data?.find(user => user.id === id)?.name
  const movements = useQuery({ queryKey: ['stock-movements', session, equipmentId, page], queryFn: () => stockListService.movements(equipmentId, page), staleTime: 0 })
  const pages = Math.max(1, Math.ceil((movements.data?.total ?? 0) / PAGE_SIZE))
  return (
    <section aria-label={`Bewegungen von ${name}`}>
      <h2>Bewegungen</h2>
      {movements.isPending && <p role="status" className="module-hint">Bewegungen werden geladen…</p>}
      {movements.error && <p role="alert">{wireError(movements.error)} <button type="button" className="btn btn--secondary btn--sm" onClick={() => void movements.refetch()}>Erneut laden</button></p>}
      {movements.data?.total === 0 && <p className="module-hint">Noch keine Bewegungen.</p>}
      {!!movements.data?.rows.length && <ol className="module-history">
        {movements.data.rows.map(row => <li key={row.id}>
          <strong>{row.label}{row.quantity !== null && ` · ${row.quantity}`}</strong>
          <span>{[route(row), stockChange(row), row.reference, row.reason].filter(Boolean).join(' · ')}{row.project_id && <> <Link to={`/projects/${row.project_id}`}>Zum Projekt</Link></>}</span>
          <span>{formatDateTime(row.at)}{actor(row.actor_id) && ` · ${actor(row.actor_id)}`}</span>
        </li>)}
      </ol>}
      {pages > 1 && <nav className="stock-pager" aria-label={`Seiten der Bewegungen von ${name}`}>
        <button type="button" className="btn btn--secondary btn--sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>Neuere</button>
        <span>Seite {page} von {pages}</span>
        <button type="button" className="btn btn--secondary btn--sm" disabled={page >= pages} onClick={() => setPage(page + 1)}>Ältere</button>
      </nav>}
    </section>
  )
}
