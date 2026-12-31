import { useState } from 'react'
import { useAuthStore } from '../../stores/authStore'
import { bucket, canMoveStock } from '../../services/locationStock'
import { useStockMove } from './useStockMove'
import './LocationStockPanel.scss'
export function LocationStockPanel({ equipmentId }: { equipmentId: string }) {
  const session = useAuthStore(s => s.sessionId)
  return <Content key={`${session}:${equipmentId}`} equipmentId={equipmentId} session={session} />
}
function Content({ equipmentId, session }: { equipmentId: string; session: string }) {
  const { data, busy, pending, error, storageError, success, refresh, move, retry } = useStockMove(equipmentId, session)
  const [from, setFrom] = useState(''), [to, setTo] = useState(''), [quantity, setQuantity] = useState(1), [reason, setReason] = useState('')
  const [kind, setKind] = useState<'available' | 'blocked'>('available')
  const stock = data.data?.stock, catalog = data.data?.catalog || []
  const name = (id: string | null) => id === null ? 'Nicht zugeordnet' : catalog.find(l => l.id === id)?.code || id
  const maximum = stock ? bucket(stock, from || null, kind) : 0
  return <section className="locationStock" aria-label="Lagerortbestand">
    <header><div><h2>Lagerortbestand</h2><p>Physisch im Lager · vorbereitete Mengen sind enthalten.</p></div><button disabled={busy || data.isFetching} onClick={refresh}>Lagerorte neu laden</button></header>
    {error && <p role="alert">{error}</p>}
    {success && <p role="status">{success}{data.error && ' Aktueller Bestand konnte noch nicht neu geladen werden.'}</p>}
    {data.isLoading && <p>Lagerortbestand wird geladen…</p>}
    {pending && <div role="alert"><p>Eine Umlagerung ist unbestätigt. Wiederholung verwendet dieselbe gespeicherte Buchung.</p>{canMoveStock() && <button disabled={busy} onClick={retry}>Umlagerung erneut senden</button>}</div>}
    {stock && !data.error && <>
      <div className="locationTable"><table><thead><tr><th>Lagerort</th><th>Physisch einsatzbereit</th><th>Gesperrt</th></tr></thead><tbody>
        {stock.locations.map(row => <tr key={row.location_id}><th>{name(row.location_id)}</th><td>{row.quantity_available}</td><td>{row.quantity_blocked}</td></tr>)}
        <tr><th>Nicht zugeordnet</th><td>{stock.unassigned_available}</td><td>{stock.unassigned_blocked}</td></tr>
        <tr className="locationTotal"><th>Im Lager gesamt</th><td>{stock.quantity_available}</td><td>{stock.quantity_blocked}</td></tr>
      </tbody></table></div>
      <p>{stock.quantity_outstanding} ausgegeben · {stock.quantity_in_transit} im Transport · {stock.prepared_remaining} noch vorbereitet</p>
      {stock.reconciliation_required && <p role="alert">Vor einer Umlagerung muss der Bestand abgeglichen werden.</p>}
      {canMoveStock() && <form onSubmit={event => { event.preventDefault(); move(stock, { from_location_id: from || null, to_location_id: to || null, quantity, stock_class: kind, reason: reason.trim() }) }}>
        <fieldset disabled={busy || pending || !!storageError || data.isFetching || stock.reconciliation_required}><legend>Bestand umlagern</legend>
          <label>Bestandsart<select value={kind} onChange={e => setKind(e.target.value as 'available' | 'blocked')}><option value="available">Einsatzbereit</option><option value="blocked">Gesperrt</option></select></label>
          <label>Von Lagerort<select aria-label="Von Lagerort" value={from} onChange={e => setFrom(e.target.value)}><option value="">Nicht zugeordnet</option>{catalog.map(l => <option key={l.id} value={l.id}>{l.code}</option>)}</select></label>
          <label>Nach Lagerort<select aria-label="Nach Lagerort" value={to} onChange={e => setTo(e.target.value)}><option value="">Nicht zugeordnet</option>{catalog.map(l => <option key={l.id} value={l.id} disabled={!l.is_active}>{l.code}{!l.is_active && " · inaktiv"}</option>)}</select></label>
          <label>Umlagerungsmenge<input aria-label="Umlagerungsmenge" type="number" required min={1} max={maximum} step={1} value={quantity} onChange={e => setQuantity(Number(e.target.value))} /><small>Am Ausgangsort: {maximum}</small></label>
          <label className="locationReason">Umlagerungsgrund<input required value={reason} onChange={e => setReason(e.target.value)} /></label>
          <button className="locationPrimary" disabled={from === to || !reason.trim() || !Number.isInteger(quantity) || quantity < 1 || quantity > maximum}>Umlagerung buchen</button>
        </fieldset>
      </form>}
      <details><summary>Umlagerungshistorie ({data.data?.history.length})</summary>{data.data?.history.length === 0 ? <p>Noch keine Umlagerungen.</p> : <div className="locationTable"><table><thead><tr><th>Zeit</th><th>Von → Nach</th><th>Menge</th><th>Grund</th></tr></thead><tbody>{data.data?.history.map(r => <tr key={r.operation_id}><td>{new Date(r.accepted_at).toLocaleString('de-DE')}</td><td>{name(r.from_location_id)} → {name(r.to_location_id)}</td><td>{r.quantity} {r.stock_class === 'blocked' ? 'gesperrt' : 'einsatzbereit'}</td><td>{r.reason}</td></tr>)}</tbody></table></div>}</details>
    </>}
  </section>
}
