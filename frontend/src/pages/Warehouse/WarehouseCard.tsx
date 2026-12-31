import { Link } from 'react-router-dom'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { warehouseKindLabels, type Place, type Placement, type Rack, type Warehouse, type WarehouseTree, type Zone } from '../../services/warehousePlaces'

/** Was auf der Seite bearbeitet werden soll; die Seite öffnet den passenden Dialog. */
export type PlaceTask =
  | { type: 'warehouse'; warehouse?: Warehouse }
  | { type: 'zone'; warehouse: Warehouse; zone?: Zone }
  | { type: 'rack'; zone: Zone; rack?: Rack }
  | { type: 'place'; place?: Place; start: Placement }
  | { type: 'close'; target: { warehouse: Warehouse } | { place: Place } }
  | { type: 'reopen'; target: { warehouse: Warehouse } | { place: Place } }
type Start = (task: PlaceTask) => void

export function PlaceList({ places, manage, start }: { places: Place[]; manage: boolean; start: Start }) {
  if (!places.length) return null
  return (
    <ul className="place-list">
      {places.map(place => (
        <li key={place.id} className={place.is_active ? undefined : 'is-inactive'}>
          <Link to={`/warehouse?place=${place.id}`} aria-label={`Bestand auf ${place.code} zeigen`}>{place.code}</Link>
          {!place.is_active && <span className="module-hint">deaktiviert</span>}
          {manage && <span className="place-list__actions">
            <button type="button" aria-label={`Platz ${place.code} bearbeiten`} onClick={() => start({ type: 'place', place, start: place })}>Bearbeiten</button>
            {place.is_active
              ? <button type="button" aria-label={`Platz ${place.code} deaktivieren`} onClick={() => start({ type: 'close', target: { place } })}>Deaktivieren</button>
              : <button type="button" aria-label={`Platz ${place.code} aktivieren`} onClick={() => start({ type: 'reopen', target: { place } })}>Aktivieren</button>}
          </span>}
        </li>
      ))}
    </ul>
  )
}

const count = (places: Place[]) => places.length === 1 ? '1 Platz' : `${places.length} Plätze`

function ZoneBranch({ zone, warehouse, racks, places, manage, start }: { zone: Zone; warehouse: Warehouse; racks: Rack[]; places: Place[]; manage: boolean; start: Start }) {
  return (
    <details className="place-branch" open={places.length <= 40}>
      <summary><strong>{zone.name}</strong> <span className="module-hint">{count(places)}</span></summary>
      {manage && <div className="place-branch__actions">
        <button type="button" onClick={() => start({ type: 'place', start: { warehouse_id: warehouse.id, zone_id: zone.id, rack_id: null } })}>Platz anlegen</button>
        <button type="button" onClick={() => start({ type: 'rack', zone })}>Regal anlegen</button>
        <button type="button" aria-label={`Zone ${zone.name} bearbeiten`} onClick={() => start({ type: 'zone', warehouse, zone })}>Umbenennen</button>
      </div>}
      <PlaceList places={places.filter(place => !place.rack_id)} manage={manage} start={start} />
      {racks.map(rack => {
        const own = places.filter(place => place.rack_id === rack.id)
        return (
          <details key={rack.id} className="place-branch" open={places.length <= 40}>
            <summary><strong>{rack.name}</strong> <span className="module-hint">{count(own)}</span></summary>
            {manage && <div className="place-branch__actions">
              <button type="button" onClick={() => start({ type: 'place', start: { warehouse_id: warehouse.id, zone_id: zone.id, rack_id: rack.id } })}>Platz anlegen</button>
              <button type="button" aria-label={`Regal ${rack.name} bearbeiten`} onClick={() => start({ type: 'rack', zone, rack })}>Umbenennen</button>
            </div>}
            <PlaceList places={own} manage={manage} start={start} />
          </details>
        )
      })}
    </details>
  )
}

export function WarehouseCard({ warehouse, tree, manage, start }: { warehouse: Warehouse; tree: WarehouseTree; manage: boolean; start: Start }) {
  const places = tree.places.filter(place => place.warehouse_id === warehouse.id), zones = tree.zones.filter(zone => zone.warehouse_id === warehouse.id)
  return (
    <section className={`module-card ${warehouse.is_active ? '' : 'module-card--muted'}`} aria-label={warehouse.name}>
      <div className="module-head">
        <div className="place-title">
          <h2>{warehouse.name}</h2>
          <StatusBadge status={warehouse.kind === 'main' ? 'planning' : 'draft'} label={warehouseKindLabels[warehouse.kind]} size="sm" />
          {!warehouse.is_active && <StatusBadge status="inactive" label="Deaktiviert" size="sm" />}
        </div>
        {warehouse.is_active && <Link to={`/warehouse?warehouse=${warehouse.id}`} aria-label={`Bestand in ${warehouse.name} zeigen`}>Bestand zeigen</Link>}
      </div>
      {(warehouse.address || warehouse.contact_name || warehouse.contact_phone || warehouse.contact_email || warehouse.capacity_description) && <div className="place-contact">
        {warehouse.address && <p className="module-text">{warehouse.address}</p>}
        {(warehouse.contact_name || warehouse.contact_phone || warehouse.contact_email) && <p>
          {warehouse.contact_name && <span>{warehouse.contact_name}</span>}
          {warehouse.contact_phone && <a href={`tel:${warehouse.contact_phone.replace(/[^+\d]/g, '')}`}>{warehouse.contact_phone}</a>}
          {warehouse.contact_email && <a href={`mailto:${encodeURIComponent(warehouse.contact_email)}`}>{warehouse.contact_email}</a>}
        </p>}
        {warehouse.capacity_description && <p className="module-hint module-text">{warehouse.capacity_description}</p>}
      </div>}
      {!places.length && !zones.length && <p className="module-hint">Noch keine Plätze. Für ein kleines Lager genügt ein einziger Platz.</p>}
      <PlaceList places={places.filter(place => !place.zone_id)} manage={manage} start={start} />
      {zones.map(zone => <ZoneBranch key={zone.id} zone={zone} warehouse={warehouse} racks={tree.racks.filter(rack => rack.zone_id === zone.id)} places={places.filter(place => place.zone_id === zone.id)} manage={manage} start={start} />)}
      {manage && <div className="module-actions">
        {warehouse.is_active ? <>
          <button type="button" className="btn btn--primary btn--sm" aria-label={`Platz in ${warehouse.name} anlegen`} onClick={() => start({ type: 'place', start: { warehouse_id: warehouse.id, zone_id: null, rack_id: null } })}>Platz anlegen</button>
          <button type="button" className="btn btn--secondary btn--sm" aria-label={`Zone in ${warehouse.name} anlegen`} onClick={() => start({ type: 'zone', warehouse })}>Zone anlegen</button>
          <button type="button" className="btn btn--secondary btn--sm" aria-label={`${warehouse.name} bearbeiten`} onClick={() => start({ type: 'warehouse', warehouse })}>Bearbeiten</button>
          <button type="button" className="btn btn--secondary btn--sm" aria-label={`${warehouse.name} deaktivieren`} onClick={() => start({ type: 'close', target: { warehouse } })}>Deaktivieren</button>
        </> : <button type="button" className="btn btn--secondary btn--sm" aria-label={`${warehouse.name} aktivieren`} onClick={() => start({ type: 'reopen', target: { warehouse } })}>Wieder aktivieren</button>}
      </div>}
    </section>
  )
}
