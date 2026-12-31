import { useEffect, useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { kindLabels, stockSortLabels } from '../../services/stockList'
import type { Place, Warehouse } from '../../services/warehousePlaces'
import type { Category } from '../../types/equipment'
import type { useStockFilters } from './useStockFilters'

interface Props { state: ReturnType<typeof useStockFilters>; categories: Category[]; warehouses: Warehouse[]; places: Place[] }

export function StockFilterBar({ state, categories, warehouses, places }: Props) {
  const { filters, change } = state
  const [search, setSearch] = useState(filters.search)
  // Zurücksetzen und "Zurück" ändern die Adresse, nicht das Eingabefeld.
  useEffect(() => setSearch(filters.search), [filters.search])
  useEffect(() => {
    if (search.trim() === filters.search) return
    const timer = setTimeout(() => change({ search: search.trim() }), 300)
    return () => clearTimeout(timer)
  })
  const choosable = places.filter(place => !filters.warehouse || place.warehouse_id === filters.warehouse)
  return (
    <section className="stock-filters" aria-label="Filter">
      <div className="module-filters">
        <Input label="Artikel suchen" type="search" maxLength={200} placeholder="Name, Artikelnummer oder Barcode" value={search} onChange={event => setSearch(event.target.value)} />
        <Select label="Lager" placeholder="Alle Lager" value={filters.warehouse} onChange={event => change({ warehouse: event.target.value, place: '' })}
          options={warehouses.map(row => ({ value: row.id, label: row.is_active ? row.name : `${row.name} (deaktiviert)` }))} />
        <Select label="Lagerplatz" placeholder="Alle Plätze" value={filters.place} onChange={event => change({ place: event.target.value })}
          options={choosable.map(row => ({ value: row.id, label: filters.warehouse || !row.warehouse_name ? row.code : `${row.warehouse_name} ${row.code}` }))} />
        <Select label="Kategorie" placeholder="Alle Kategorien" value={filters.category} onChange={event => change({ category: event.target.value })}
          options={categories.map(row => ({ value: row.id, label: row.name }))} />
        <div className="stock-filters__sort">
          <Select label="Sortieren nach" value={filters.sort} onChange={event => change({ sort: event.target.value, dir: '' })}
            options={Object.entries(stockSortLabels).map(([value, label]) => ({ value, label }))} />
        </div>
      </div>
      <div className="stock-filters__switches">
        <label><input type="checkbox" checked={filters.low} onChange={event => change({ low: event.target.checked ? '1' : '' })} /> Nur unter Mindestbestand</label>
        <label><input type="checkbox" checked={filters.kind === 'consumable'} onChange={event => change({ kind: event.target.checked ? 'consumable' : '' })} /> Nur {kindLabels.consumable}</label>
        {state.filtered && <button type="button" className="btn btn--secondary btn--sm" onClick={state.reset}>Filter zurücksetzen</button>}
      </div>
    </section>
  )
}
