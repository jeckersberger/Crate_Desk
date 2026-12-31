import { Link } from 'react-router-dom'
import { holdSources, type EquipmentHold } from '../../types/equipmentHold'

/** Zeigt, warum Material nicht verliehen werden darf. */
export function HoldList({ holds }: { holds: EquipmentHold[] }) {
  if (!holds.length) return null
  return <div role="alert" className="holdList">
    <strong>Verleihsperre: Dieses Material darf bis zur Freigabe durch die Werkstatt nicht ausgegeben werden.</strong>
    <ul>{holds.map(hold => <li key={hold.reference_id}>{hold.quantity} Stück · {hold.reason.startsWith(holdSources[hold.source]) ? hold.reason : `${holdSources[hold.source]}: ${hold.reason}`}</li>)}</ul>
    <Link to="/maintenance">Zur Werkstatt</Link>
  </div>
}
