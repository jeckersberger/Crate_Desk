import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Boxes } from 'lucide-react'
import { Link } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { categoryApi } from '../../services/api'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { stockListService, stockSortLabels, type StockListItem, type StockSort } from '../../services/stockList'
import { warehousePlaces } from '../../services/warehousePlaces'
import { useAuthStore } from '../../stores/authStore'
import type { Category } from '../../types/equipment'
import { MoveStockDialog } from './MoveStockDialog'
import { StockFilterBar } from './StockFilterBar'
import { StockRow } from './StockRow'
import { STOCK_PAGE_SIZE, useStockFilters } from './useStockFilters'
import '../../styles/modulePage.scss'
import './Stock.scss'

const columns: { sort?: StockSort; label: string; number?: boolean }[] = [
  { sort: 'name', label: stockSortLabels.name }, { sort: 'category', label: stockSortLabels.category }, { label: 'Lagerplätze' },
  { sort: 'in_stock', label: stockSortLabels.in_stock, number: true }, { sort: 'issued', label: stockSortLabels.issued, number: true },
  { sort: 'blocked', label: stockSortLabels.blocked, number: true }, { sort: 'minimum', label: 'Mindestens', number: true }, { sort: 'status', label: stockSortLabels.status },
]

/** Lagerübersicht: alle Artikel mit Plätzen, Mengen und Mindestbestand. */
export default function WarehousePage() {
  const session = useAuthStore(state => state.sessionId), { write, manage } = usePermissions()
  const state = useStockFilters(), { filters, query, change, sortBy } = state
  const [open, setOpen] = useState<string | null>(null), [moving, setMoving] = useState<StockListItem | null>(null)
  const stock = useQuery({ queryKey: ['stock-list', session, query], queryFn: () => stockListService.list(query), placeholderData: keepPreviousData, staleTime: 0 })
  const categories = useQuery({ queryKey: ['categories', session], queryFn: () => categoryApi.list() as Promise<Category[]> })
  const warehouses = useQuery({ queryKey: ['warehouses', session], queryFn: warehousePlaces.warehouses })
  const places = useQuery({ queryKey: ['warehouse-places', session], queryFn: warehousePlaces.directory })
  const total = stock.data?.total ?? 0, pages = Math.max(1, Math.ceil(total / STOCK_PAGE_SIZE))

  return (
    <div className="module-ui stock-page">
      <div className="module-head">
        <div>
          <h1>Lager</h1>
          <p className="module-hint">Was liegt wo, was ist unterwegs und was muss nachbestellt werden.</p>
        </div>
        {write && <Link className="btn btn--primary" to="/warehouse/bookings">Wareneingang buchen</Link>}
      </div>
      <StockFilterBar state={state} categories={Array.isArray(categories.data) ? categories.data : []} warehouses={warehouses.data ?? []} places={places.data ?? []} />
      {(warehouses.error || places.error) && <p className="module-hint" role="alert">Lager und Plätze konnten nicht geladen werden. Der Filter dafür ist gerade leer, die Liste bleibt nutzbar.</p>}
      {stock.isPending && <SkeletonTable rows={8} columns={6} />}
      {stock.error && <ErrorState title="Bestand konnte nicht geladen werden" description={wireError(stock.error)} onRetry={() => void stock.refetch()} />}
      {stock.data && !stock.error && (stock.data.rows.length === 0
        ? filters.page > 1 && total > 0
          ? <EmptyState icon={Boxes} title="Diese Seite gibt es nicht mehr" actionLabel="Zur ersten Seite" onAction={() => change({ page: '' })} />
          : state.filtered
            ? <EmptyState icon={Boxes} title={filters.low ? 'Kein Artikel unter Mindestbestand' : 'Kein Artikel gefunden'} description="Mit diesen Filtern gibt es keinen Treffer." actionLabel="Filter zurücksetzen" onAction={state.reset} />
            : <EmptyState icon={Boxes} title="Noch keine Artikel" description="Legen Sie unter Equipment Geräte oder Verbrauchsmaterial an. Danach erscheinen sie hier mit ihrem Bestand." />
        : <>
          <div className="module-table-wrap" aria-busy={stock.isPlaceholderData}>
            <table className="module-table stock-table">
              <caption className="sr-only">Bestand je Artikel</caption>
              <thead><tr>
                {columns.map(({ sort, label, number }) => (
                  <th key={label} scope="col" className={number ? 'is-number' : undefined} aria-sort={sort === filters.sort ? filters.descending ? 'descending' : 'ascending' : undefined}>
                    {sort ? <button type="button" onClick={() => sortBy(sort)}>{label}<span aria-hidden="true">{sort === filters.sort ? filters.descending ? ' ↓' : ' ↑' : ''}</span></button> : label}
                  </th>
                ))}
                <th scope="col"><span className="sr-only">Aktion</span></th>
              </tr></thead>
              <tbody>
                {stock.data.rows.map(item => <StockRow key={item.id} item={item} open={open === item.id} canMove={write} canManage={manage}
                  onToggle={() => setOpen(open === item.id ? null : item.id)} onMove={() => setMoving(item)} />)}
              </tbody>
            </table>
          </div>
          <nav className="stock-pager" aria-label="Seiten der Bestandsliste">
            <span role="status">{(filters.page - 1) * STOCK_PAGE_SIZE + 1}–{Math.min(filters.page * STOCK_PAGE_SIZE, total)} von {total} Artikeln</span>
            {pages > 1 && <>
              <button type="button" className="btn btn--secondary btn--sm" disabled={filters.page <= 1} onClick={() => change({ page: String(filters.page - 1) })}>Vorherige Seite</button>
              <button type="button" className="btn btn--secondary btn--sm" disabled={filters.page >= pages} onClick={() => change({ page: String(filters.page + 1) })}>Nächste Seite</button>
            </>}
          </nav>
        </>)}
      {moving && <MoveStockDialog equipmentId={moving.id} name={moving.name} unit={moving.unit} onClose={() => setMoving(null)} />}
    </div>
  )
}
