import { useState } from 'react'
import { Link } from 'react-router-dom'
import { placeName, type StockListItem } from '../../services/stockList'
import { StockMovements } from './StockMovements'
import { WarehouseMinimumDialog } from './WarehouseMinimumDialog'

export function StockDetails({ item, canMove, canManage }: { item: StockListItem; canMove: boolean; canManage: boolean }) {
  const [editing, setEditing] = useState(false)
  return (
    <div className="stock-detail">
      <section aria-label={`Lagerplätze von ${item.name}`}>
        <h2>Lagerplätze</h2>
        {item.places.length || item.unassigned || item.in_transit ? (
          <table className="module-table">
            <thead><tr><th scope="col">Platz</th><th scope="col" className="is-number">Einsatzbereit</th><th scope="col" className="is-number">Gesperrt</th></tr></thead>
            <tbody>
              {item.places.map(place => <tr key={place.location_id}><td>{placeName(place)}</td><td className="is-number">{place.in_stock}</td><td className="is-number">{place.blocked}</td></tr>)}
              {item.unassigned > 0 && <tr><td>Ohne Platz</td><td className="is-number" colSpan={2}>{item.unassigned}</td></tr>}
              {item.in_transit > 0 && <tr><td>Unterwegs zwischen Lagern</td><td className="is-number" colSpan={2}>{item.in_transit}</td></tr>}
            </tbody>
          </table>
        ) : <p className="module-hint">Im Lager liegt nichts von diesem Artikel.</p>}
        {item.minimums.length > 0 && <>
          <h3>Mindestbestand je Lager</h3>
          <ul className="stock-minimums">
            {item.minimums.map(row => <li key={row.warehouse_id} className={row.in_stock < row.minimum_stock ? 'is-warning' : undefined}>
              {row.warehouse_name || 'Unbekanntes Lager'}: {row.in_stock} von mindestens {row.minimum_stock}
            </li>)}
          </ul>
        </>}
        <div className="stock-detail__actions">
          <Link to={`/equipment/${item.id}`}>Artikel öffnen</Link>
          {canMove && !item.loan_partner && <Link to={`/warehouse/bookings?equipment=${item.id}`}>Wareneingang buchen</Link>}
          {canManage && !item.loan_partner && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setEditing(true)}>Mindestbestand je Lager</button>}
        </div>
      </section>
      <StockMovements equipmentId={item.id} name={item.name} />
      {editing && <WarehouseMinimumDialog item={item} onClose={() => setEditing(false)} />}
    </div>
  )
}
