import { ChevronDown, ChevronRight } from 'lucide-react'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { placeName, stockStatusLabels, type StockListItem, type StockStatus } from '../../services/stockList'
import { StockDetails } from './StockDetails'

const SHOWN_PLACES = 3
const badge: Record<StockStatus, string> = { empty: 'damaged', low: 'pending', out: 'in_transit', ok: 'available' }

function Places({ item }: { item: StockListItem }) {
  const rows = item.places.map(place => ({ key: place.location_id, name: placeName(place), count: place.in_stock + place.blocked }))
  if (item.unassigned > 0) rows.push({ key: 'none', name: 'Ohne Platz', count: item.unassigned })
  if (!rows.length) return <span className="module-hint">–</span>
  return <>
    {rows.slice(0, SHOWN_PLACES).map(row => `${row.name} (${row.count})`).join(', ')}
    {rows.length > SHOWN_PLACES && <span className="module-hint"> und {rows.length - SHOWN_PLACES} weitere</span>}
  </>
}

interface Props { item: StockListItem; open: boolean; canMove: boolean; canManage: boolean; onToggle: () => void; onMove: () => void }

export function StockRow({ item, open, canMove, canManage, onToggle, onMove }: Props) {
  const detailId = `stock-${item.id}`
  return <>
    <tr className={open ? 'is-open' : undefined}>
      <th scope="row" className="stock-article">
        <button type="button" aria-expanded={open} aria-controls={open ? detailId : undefined} onClick={onToggle}>
          {open ? <ChevronDown size={16} aria-hidden="true" /> : <ChevronRight size={16} aria-hidden="true" />}
          <span>{item.name}<small>{[item.loan_partner && `Leihgerät von ${item.loan_partner}`, item.sku, item.kind === 'consumable' ? `Verbrauch, ${item.unit}` : ''].filter(Boolean).join(' · ') || 'Ohne Artikelnummer'}</small></span>
        </button>
      </th>
      <td data-label="Kategorie" className={`stock-category ${item.category_name ? '' : 'is-empty'}`}>{item.category_name || '–'}</td>
      <td data-label="Lagerplätze" className="stock-places"><Places item={item} /></td>
      <td data-label="Im Lager" className="is-number"><strong>{item.in_stock}</strong>{item.in_selection !== null && <small>davon hier {item.in_selection}</small>}</td>
      <td data-label="Ausgegeben" className="is-number">{item.issued}</td>
      <td data-label="Gesperrt" className="is-number">{item.blocked}</td>
      <td data-label="Mindestbestand" className="is-number">{item.minimum_stock || '–'}</td>
      <td className="stock-status"><StatusBadge status={badge[item.status]} label={stockStatusLabels[item.status]} size="sm" /></td>
      <td className="stock-action">{canMove && <button type="button" className="btn btn--secondary btn--sm" aria-label={`${item.name} umlagern`} disabled={!item.in_stock && !item.blocked && !item.unassigned} onClick={onMove}>Umlagern</button>}</td>
    </tr>
    {open && <tr className="stock-detail-row"><td colSpan={9} id={detailId}><StockDetails item={item} canMove={canMove} canManage={canManage} /></td></tr>}
  </>
}
