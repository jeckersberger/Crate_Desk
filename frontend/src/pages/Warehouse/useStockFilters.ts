import { useAddressFilters } from '../../hooks/useAddressFilters'
import { stockSortLabels, type ArticleKind, type StockListQuery, type StockSort } from '../../services/stockList'

export const STOCK_PAGE_SIZE = 25
const filterKeys = ['search', 'category', 'warehouse', 'place', 'kind', 'low'] as const

export interface StockFilters { search: string; category: string; warehouse: string; place: string; kind: ArticleKind | ''; low: boolean; sort: StockSort; descending: boolean; page: number }

/** Filter, Sortierung und Seite stehen in der Adresse: teilbar, und "Zurück" führt zur selben Ansicht. */
export function useStockFilters() {
  const [params, change] = useAddressFilters()
  const kind = params.get('kind'), sort = params.get('sort'), page = Number(params.get('page'))
  const filters: StockFilters = {
    search: params.get('search') ?? '', category: params.get('category') ?? '', warehouse: params.get('warehouse') ?? '', place: params.get('place') ?? '',
    kind: kind === 'device' || kind === 'consumable' ? kind : '', low: params.get('low') === '1',
    sort: sort && Object.keys(stockSortLabels).includes(sort) ? sort as StockSort : 'name', descending: params.get('dir') === 'desc',
    page: Number.isSafeInteger(page) && page > 0 ? page : 1,
  }
  const query: StockListQuery = {
    search: filters.search || undefined, category_id: filters.category || undefined, warehouse_id: filters.warehouse || undefined, location_id: filters.place || undefined,
    kind: filters.kind || undefined, low: filters.low || undefined, sort: filters.sort, dir: filters.descending ? 'desc' : undefined, page: filters.page, per_page: STOCK_PAGE_SIZE,
  }
  return {
    filters, query, change, filtered: filterKeys.some(key => params.get(key)),
    reset: () => change(Object.fromEntries(filterKeys.map(key => [key, '']))),
    /** Dieselbe Spalte noch einmal dreht die Richtung um. */
    sortBy: (sort: StockSort) => change({ sort, dir: filters.sort === sort && !filters.descending ? 'desc' : '' }),
  }
}
