import { useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useAuthStore } from '../../stores/authStore'
import { canManageStock, equipmentStock } from '../../services/equipmentStock'
import { rentalError } from '../../services/projectRental'
import { stockConditions, conditionValid } from '../../types/equipmentStock'
import { EquipmentStockForm } from './EquipmentStockForm'
import './EquipmentStockPanel.scss'

export function EquipmentStockPanel({ equipmentId }: { equipmentId: string }) {
  const session = useAuthStore(state => state.sessionId)
  return <StockContent key={`${session}:${equipmentId}`} equipmentId={equipmentId} session={session} />
}
function StockContent({ equipmentId, session }: { equipmentId: string; session: string }) {
  const token = useAuthStore(state => state.token)
  const manager = canManageStock(token)
  const queryClient = useQueryClient()
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)
  const [refreshFailed, setRefreshFailed] = useState(false)
  const lock = useRef(false)
  const data = useQuery({ queryKey: ['equipment-stock', session, equipmentId], queryFn: () => equipmentStock.load(equipmentId), retry: false })
  let pending = false
  let storageError = ''
  try { pending = !!equipmentStock.pending(equipmentId) } catch (failure) { storageError = rentalError(failure) }
  const stock = data.data?.stock
  const disabled = busy || pending || !!storageError || data.isFetching || !!data.error || refreshFailed
  async function refresh() {
    const result = await data.refetch()
    setRefreshFailed(!!result.error)
    if (result.error) throw result.error
  }
  async function run(action: () => Promise<void>) {
    if (lock.current) return false
    lock.current = true; setBusy(true); setError(''); setSuccess('')
    try {
      await action()
      // A replay receipt describes its historical operation, never today's stock.
      setRefreshFailed(true)
      await refresh()
      await Promise.all([queryClient.invalidateQueries({ queryKey: ['equipment', equipmentId] }), queryClient.invalidateQueries({ queryKey: ['equipment-list'] })])
      setSuccess('Bestandsänderung bestätigt. Aktueller Bestand und Historie wurden neu geladen.')
      return true
    } catch (failure) { setRefreshFailed(true); setError(rentalError(failure)); return false }
    finally { lock.current = false; setBusy(false) }
  }
  return <section className="equipmentStock" aria-label="Bestand prüfen">
    <header><h2>Bestand</h2><button disabled={busy || data.isFetching} onClick={() => void refresh().catch(failure => setError(rentalError(failure)))}>Bestand neu laden</button></header>
    {(error || storageError) && <p role="alert">{error || storageError}</p>}
    {success && <p role="status">{success}</p>}
    {(data.error || refreshFailed) && <p role="alert">Vor weiterer Änderung müssen aktueller Bestand und Historie erfolgreich neu geladen werden. Bitte erneut laden.</p>}
    {data.isLoading && <p>Bestand wird geladen…</p>}
    {pending && <div role="alert"><p>Eine Bestandsänderung ist unbestätigt. Die gespeicherten Mengen und der Grund bleiben für die Wiederholung unverändert.</p>
      {manager && <button disabled={busy} onClick={() => void run(() => equipmentStock.retry(equipmentId))}>Bestandsänderung erneut senden</button>}</div>}
    {stock && <>
      <dl className="stockCounts">{[
        ['Gesamt', stock.quantity_total], ['Verfügbar', stock.quantity_available], ['Gesperrt', stock.quantity_blocked], ...(stock.quantity_held ? [['Mit Verleihsperre', stock.quantity_held]] : []), ['Ausgegeben', stock.quantity_outstanding], ['Im Transport', stock.quantity_in_transit], ['Noch vorbereitet', stock.prepared_remaining],
      ].map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
      <p>{conditionValid(stock.condition) ? stockConditions[stock.condition] : `Ungeprüfter Zustand: ${stock.condition}`} · {stock.status === 'in_maintenance' ? 'In Wartung' : stock.status === 'retired' ? 'Ausgemustert' : 'Lagerbestand'}{!stock.is_active && ' · Inaktiv'}</p>
      {stock.holds.length > 0 && <p role="alert" className="holdList">Verleihsperre: Gesperrtes Material darf nicht ausgegeben werden. Einzelheiten unter „Verleihsperren“.</p>}
      {stock.reconciliation_required && <p role="alert">Bestandsabgleich erforderlich. Die gespeicherten Mengen müssen ausdrücklich geprüft werden.</p>}
      {stock.conflicts.length > 0 && <ul aria-label="Bestandskonflikte">{stock.conflicts.map((conflict, index) => <li key={`${conflict.code}:${index}`}>{conflict.message} · benötigt {conflict.required}, verfügbar {conflict.available}</li>)}</ul>}
      {manager ? <EquipmentStockForm key={stock.stock_revision} stock={stock} disabled={disabled} run={run} /> : <p>Bestandsänderungen können Administratoren und Manager bestätigen.</p>}
      <details className="stockHistory"><summary>Bestandshistorie ({data.data?.receipts.length || 0})</summary>
        {data.data?.receipts.length ? <div className="stockHistoryScroll"><table><thead><tr><th>Zeit / Aktion</th><th>Verfügbar</th><th>Gesperrt</th><th>Im Transport</th><th>Grund / Bearbeiter</th></tr></thead><tbody>
          {data.data.receipts.map(receipt => <tr key={receipt.operation_id}><td>{new Date(receipt.accepted_at).toLocaleString('de-DE')}<br />{receipt.action.startsWith('transfer_') ? ({ transfer_dispatched: 'Transfer versendet', transfer_received: 'Transfer eingegangen', transfer_returned: 'Transfer zurückgenommen', transfer_loss: 'Transferverlust' }[receipt.action] || receipt.action) : receipt.action === 'checkout' ? 'Projekt-Ausgabe' : receipt.action === 'checkin' ? 'Projekt-Rücknahme' : receipt.action === 'count_completed' ? 'Inventur abgeschlossen' : receipt.action === 'release_repaired' ? 'Reparaturfreigabe' : 'Bestandsprüfung'}</td>
            <td>{receipt.before.quantity_available} → {receipt.after.quantity_available}</td><td>{receipt.before.quantity_blocked} → {receipt.after.quantity_blocked}</td>
            <td>{receipt.before.quantity_in_transit} → {receipt.after.quantity_in_transit}</td><td>{receipt.reason}<br /><small>Benutzer {receipt.actor_id}</small></td></tr>)}
        </tbody></table></div> : <p>Noch keine Bestandsbewegungen protokolliert.</p>}
      </details>
    </>}
  </section>
}
