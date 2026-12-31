import { stockConditions } from '../../types/equipmentStock'
import type { WarehouseReceipt } from '../../services/warehouseBookingProof'
import type { StockLocation } from '../../services/locationStock'
export function WarehouseBookingReceipt({ receipt: r, locations }: { receipt: WarehouseReceipt; locations: StockLocation[] }) {
  return <section className="countPanel" aria-label="Bestätigter Buchungsbeleg"><h2>{r.action === 'receive_stock' ? 'Wareneingang' : 'Schadenssperre'} bestätigt</h2>
    <p>{new Date(r.accepted_at).toLocaleString('de-DE')} · {r.quantity} Stück · {stockConditions[r.condition]} · {r.location_id ? locations.find(l => l.id === r.location_id)?.code || `Lagerort ${r.location_id.slice(0, 8)}` : 'Nicht zugeordnet'}</p>
    <p>Grund: {r.reason}{r.reference && <> · Referenz: {r.reference}</>}</p>
    <table><thead><tr><th>Bestand</th><th>Vorher</th><th>Nachher</th></tr></thead><tbody>{([['Gesamt', 'quantity_total'], ['Verfügbar', 'quantity_available'], ['Gesperrt', 'quantity_blocked'], ['Ausgegeben', 'quantity_outstanding'], ['Im Transport', 'quantity_in_transit'], ['Vorbereitet', 'prepared_remaining']] as const).map(([name, key]) => <tr key={key}><td>{name}</td><td>{r.before[key]}</td><td>{r.after[key]}</td></tr>)}</tbody></table>
    <p>Historischer Buchungsbeleg. Der aktuelle Bestand kann inzwischen abweichen.</p>
    {r.after.conflicts.length > 0 && <div role="alert"><h3>Planungskonflikte nach der Buchung</h3><ul>{r.after.conflicts.map((c, i) => <li key={i}>{c.message} · benötigt {c.required}, verfügbar {c.available}</li>)}</ul></div>}
    <details><summary>Technische Belegangaben</summary><p>Auftrag: {r.operation_id}<br />Artikel: {r.equipment_id}<br />Gebucht durch: {r.actor_id}<br />Prüfsumme: {r.sha256}</p></details>
  </section>
}
