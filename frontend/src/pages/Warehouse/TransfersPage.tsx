import { useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { useAuthStore } from '../../stores/authStore'
import { canManageStock } from '../../services/equipmentStock'
import { canMoveStock, locationCatalog } from '../../services/locationStock'
import { stockTransfers } from '../../services/stockTransfers'
import { rentalError } from '../../services/projectRental'
import { transferActions, transferStatus, type TransferResult } from '../../types/stockTransfers'
import { TransferSetup } from './TransferSetup'
import { TransferEditor } from './TransferEditor'
import { LegacyTransfers } from './LegacyTransfers'
import './StockCount.scss'
import './Transfers.scss'
export default function TransfersPage() { const session = useAuthStore(s => s.sessionId); return <Content key={session} session={session} /> }
function Content({ session }: { session: string }) {
  const manager = canManageStock(useAuthStore(s => s.token)), writable = canMoveStock(), client = useQueryClient(), lock = useRef(false)
  const [params, setParams] = useSearchParams(), id = params.get('transfer') || ''
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), [success, setSuccess] = useState(''), [refreshFailed, setRefreshFailed] = useState(false)
  const list = useQuery({ queryKey: ['stock-transfers', session], queryFn: stockTransfers.list, retry: false })
  const catalog = useQuery({ queryKey: ['transfer-catalog', session], queryFn: locationCatalog, retry: false })
  const detail = useQuery({ queryKey: ['stock-transfer', session, id], queryFn: () => stockTransfers.detail(id), enabled: !!id, retry: false })
  const history = useQuery({ queryKey: ['stock-transfer-history', session, id], queryFn: () => stockTransfers.history(id), enabled: !!id, retry: false })
  let pending = false, storageError = '', accepted: TransferResult | null = null
  try { pending = !!stockTransfers.pending(); accepted = stockTransfers.accepted() } catch (e) { storageError = rentalError(e) }
  async function refresh(transferId = id) {
    setRefreshFailed(true)
    await Promise.all([client.fetchQuery({ queryKey: ['stock-transfers', session], queryFn: stockTransfers.list, staleTime: 0 }), client.fetchQuery({ queryKey: ['transfer-catalog', session], queryFn: locationCatalog, staleTime: 0 }), ...(transferId ? [client.fetchQuery({ queryKey: ['stock-transfer', session, transferId], queryFn: () => stockTransfers.detail(transferId), staleTime: 0 }), client.fetchQuery({ queryKey: ['stock-transfer-history', session, transferId], queryFn: () => stockTransfers.history(transferId), staleTime: 0 })] : [])])
    setRefreshFailed(false)
  }
  async function run(fn: () => Promise<TransferResult | null>) {
    if (lock.current) return false
    lock.current = true; setBusy(true); setError(''); setSuccess('')
    try { const receipt = await fn(); if (!receipt) throw new Error('Keine bestätigte Transferbuchung vorhanden.'); setSuccess(`${transferActions[receipt.action]} bestätigt.`); setParams({ transfer: receipt.transfer_id }); await refresh(receipt.transfer_id); await Promise.all(['located-stock', 'equipment-stock', 'location-selector', 'transfer-setup-stock'].map(key => client.invalidateQueries({ queryKey: [key] }))); return true }
    catch (e) { setError(rentalError(e)); setRefreshFailed(true); return false } finally { lock.current = false; setBusy(false) }
  }
  const disabled = busy || pending || !!storageError || refreshFailed || detail.isFetching || !!detail.error || catalog.isFetching || !!catalog.error
  return <main className="stockCountPage stockTransferPage"><header><div><h1>Lagertransfers</h1><p>Material versenden, Teilmengen annehmen und offene Transportmengen klären.</p></div><div className="countActions countNoPrint"><button disabled={busy} onClick={() => void refresh().catch(e => setError(rentalError(e)))}>Transferdaten neu laden</button>{detail.data && !detail.error && history.data && !history.error && <button disabled={busy || detail.isFetching || history.isFetching || refreshFailed} onClick={() => window.print()}>Transferbericht drucken / PDF</button>}</div></header>
    {(error || storageError) && <p role="alert">{error || storageError}</p>}{success && <p role="status">{success}</p>}{refreshFailed && <p role="alert">Aktuelle Transferdaten vor weiteren Änderungen neu laden. Bestätigte Buchungen werden nicht wiederholt.</p>}
    {pending && <section className="countPanel" role="alert"><p>Eine Transferbuchung ist unbestätigt. Die gespeicherten Mengen und Bestandsstände bleiben für die Wiederholung unverändert.</p>{writable && <button disabled={busy} onClick={() => void run(stockTransfers.retry)}>Gespeicherte Transferbuchung erneut senden</button>}</section>}
    {accepted && (!id || accepted.transfer_id === id) && <section className="countPanel" aria-label="Gespeicherte Transferbestätigung"><p>Auf diesem Gerät bestätigt: {transferActions[accepted.action]} · {new Date(accepted.accepted_at).toLocaleString('de-DE')}<br />Buchung {accepted.operation_id} · Benutzer {accepted.actor_id}<br />{accepted.reason}</p><button className="countNoPrint" disabled={busy} onClick={() => { setParams({ transfer: accepted!.transfer_id }); void refresh(accepted!.transfer_id).catch(e => setError(rentalError(e))) }}>Bestätigten Transfer laden</button></section>}
    {catalog.error && <p role="alert">{rentalError(catalog.error)}</p>}{manager && catalog.data && <TransferSetup catalog={catalog.data} disabled={busy || pending || !!storageError || catalog.isFetching} create={(notes, items) => run(() => stockTransfers.create(notes, items))} />}
    <section className="countPanel countNoPrint"><h2>Transferaufträge</h2>{list.isLoading ? <p>Transferaufträge werden geladen…</p> : list.error ? <p role="alert">{rentalError(list.error)}</p> : list.data?.length === 0 ? <p>Noch keine Lagertransfers geplant.</p> : <div className="countTable"><table><thead><tr><th>Bezeichnung</th><th>Geplant am</th><th>Status</th><th>Positionen</th><th /></tr></thead><tbody>{list.data?.map(t => <tr key={t.id}><td>{t.notes || 'Ohne Bezeichnung'}</td><td>{new Date(t.created_at).toLocaleString('de-DE')}</td><td>{transferStatus[t.status]}</td><td>{t.line_count}</td><td><button disabled={busy} onClick={() => { setParams({ transfer: t.id }); setError(''); setSuccess(''); setRefreshFailed(false) }}>Transfer öffnen</button></td></tr>)}</tbody></table></div>}</section>
    {id && <section className="countPanel">{detail.isLoading ? <p>Transfer und aktueller Bestand werden geladen…</p> : detail.error ? <p role="alert">{rentalError(detail.error)}</p> : detail.data && <TransferEditor key={`${id}:${detail.data.transfer.revision}:${detail.dataUpdatedAt}`} detail={detail.data} catalog={catalog.data || []} manager={manager} writable={writable} disabled={disabled} run={run} />}</section>}
    {id && <section className="countPanel"><h2>Buchungsprotokoll</h2>{history.isLoading ? <p>Protokoll wird geladen…</p> : history.error ? <p role="alert">{rentalError(history.error)}</p> : <div className="countTable"><table><thead><tr><th>Zeit / Aktion</th><th>Bearbeiter / Grund</th><th>Bestandsänderungen</th></tr></thead><tbody>{history.data?.map(r => <tr key={r.operation_id}><td>{new Date(r.accepted_at).toLocaleString('de-DE')}<br />{transferActions[r.action]}<br /><small>{r.operation_id}</small></td><td>{r.actor_id}<br />{r.reason}</td><td>{r.changes.map(c => <div key={c.equipment_id}>{r.lines.find(l => l.equipment_id === c.equipment_id)?.equipment_name}: einsatzbereit {c.before.quantity_available} → {c.after.quantity_available}, gesperrt {c.before.quantity_blocked} → {c.after.quantity_blocked}, Transport {c.before.quantity_in_transit} → {c.after.quantity_in_transit}, Gesamt {c.before.quantity_total} → {c.after.quantity_total}</div>)}</td></tr>)}</tbody></table></div>}</section>}
    <LegacyTransfers session={session} />
  </main>
}
