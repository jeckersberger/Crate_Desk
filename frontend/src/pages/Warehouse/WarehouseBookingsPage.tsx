import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { api } from '../../services/api'
import { useAuthStore } from '../../stores/authStore'
import { assertCountSelection, captureCountSelection, countSelectionServer, type CountEquipmentChoice } from '../../services/countEquipment'
import { canMoveStock, locationCatalog, uuid } from '../../services/locationStock'
import { record, unwrapStock } from '../../types/equipmentStock'
import { rentalError } from '../../services/projectRental'
import { pendingWarehouse, warehouseBookings, type PendingWarehouse } from '../../services/warehouseBookings'
import { parseWarehouseCopy, saveWarehouseLocal, warehouseCopies, warehouseCopy, type WarehouseCopy } from '../../services/warehouseBookingStorage'
import type { WarehouseReceipt } from '../../services/warehouseBookingProof'
import { FlightcaseEquipmentPicker } from './FlightcaseEquipmentPicker'
import { WarehouseBookingForm } from './WarehouseBookingForm'
import { WarehouseBookingReceipt } from './WarehouseBookingReceipt'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { useDeviceChoice } from '../../components/DeviceChoice/DeviceChoice'
import { useScanFocus } from '../../hooks/useScanFocus'
import { hasCode, resolveCode } from '../../services/scanResolve'
import './StockCount.scss'
const networkFailure = (e: unknown) => axios.isAxiosError(e) && (!e.response || e.response.status >= 500)
const errorText = (e: unknown) => rentalError(e) === 'Network Error' ? 'Server nicht erreichbar. Lokale Eingaben und offene Aufträge bleiben gespeichert.' : rentalError(e)
export default function WarehouseBookingsPage() {
  const session = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}`)
  return <Content key={`${session}:${countSelectionServer()}`} />
}
function Content() {
  const [scope] = useState(captureCountSelection), [params, setParams] = useSearchParams(), id = params.get('equipment') || ''
  const [version, setVersion] = useState(0), [historyPage, setHistoryPage] = useState(1), [busy, setBusy] = useState(false), [error, setError] = useState(''), [notice, setNotice] = useState('')
  const [cached, setCached] = useState<WarehouseCopy | null>(null), [copies, setCopies] = useState<WarehouseCopy[]>([]), [receipt, setReceipt] = useState<WarehouseReceipt | null>(null)
  const [confirmResolve, setConfirmResolve] = useState(false)
  const [identifier, setIdentifier] = useState(''), [kind, setKind] = useState<'barcode' | 'rfid'>('barcode'), input = useRef<HTMLInputElement>(null), locked = useRef(false)
  const { choose, dialog } = useDeviceChoice()
  const refocus = useScanFocus(input, busy)
  const writable = canMoveStock()
  const detail = useQuery({ queryKey: ['warehouse-booking-stock', scope, id], enabled: uuid(id), retry: false, networkMode: 'always', gcTime: 0, queryFn: async () => {
    const [raw, stock, locations] = await Promise.all([api.get(`/api/v1/equipment/${id}`, { authSession: scope }).then(r => unwrapStock(r.data)), warehouseBookings.snapshot(scope, id), locationCatalog()])
    assertCountSelection(scope)
    if (!record(raw) || raw.id !== id) throw new Error('Artikelantwort gehört nicht zur aktuellen Auswahl.')
    const copy = parseWarehouseCopy(scope, { equipment: raw, stock, locations, savedAt: new Date().toISOString() }); saveWarehouseLocal(scope, `copy:${id}`, copy); return copy
  } })
  const history = useQuery({ queryKey: ['warehouse-booking-history', scope, id, historyPage], enabled: uuid(id), retry: false, networkMode: 'always', gcTime: 0, queryFn: () => warehouseBookings.history(scope, id, historyPage) })
  useEffect(() => { let alive = true; void (async () => {
    const local = warehouseCopies(scope), copy = uuid(id) ? warehouseCopy(scope, id) : null
    const accepted = uuid(id) ? await warehouseBookings.accepted(scope, id) : null, resolution = uuid(id) ? await warehouseBookings.resolution(scope, id) : null
    assertCountSelection(scope); if (alive) { setCached(copy); setCopies(local); setReceipt(accepted); if (resolution?.outcome === 'cancelled') setNotice('Der offene Auftrag wurde serverseitig gesperrt und nicht gebucht. Entwurf bleibt erhalten; aktuellen Bestand laden und erneut prüfen.') }
  })().catch(e => { if (alive) setError(errorText(e)) }); return () => { alive = false } }, [scope, id, version, detail.data])
  useEffect(() => { const changed = () => setVersion(v => v + 1); window.addEventListener('storage', changed); return () => window.removeEventListener('storage', changed) }, [])
  let pending: PendingWarehouse | null = null, storageError = ''
  try { if (uuid(id)) pending = pendingWarehouse(scope, id) } catch (e) { storageError = errorText(e) }
  const copy = detail.error && !networkFailure(detail.error) ? null : detail.data || (cached?.equipment.id === id ? cached : null)
  const offline = !!copy && (!detail.data || !!detail.error), disabled = busy || !!pending || !!storageError
  function open(row: CountEquipmentChoice | string) { assertCountSelection(scope); setParams({ equipment: typeof row === 'string' ? row : row.id }); setHistoryPage(1); setReceipt(null); setError(''); setNotice('') }
  async function identify() {
    if (locked.current) return; locked.current = true; setBusy(true); setError('')
    try {
      const code = identifier.trim(); if (!code || code.length > 255) throw new Error('Artikelkennung eingeben (maximal 255 Zeichen).')
      let local = false
      try {
        const raw = await resolveCode(code, kind, scope, choose); assertCountSelection(scope)
        if (!record(raw) || !uuid(raw.id) || raw.tenant_id !== scope.tenantId || typeof raw.name !== 'string' || !raw.name || !hasCode(raw, kind === 'rfid' ? 'rfid_tag' : 'barcode', kind === 'rfid' ? code.toUpperCase() : code)) throw new Error('Kennung wurde nicht eindeutig für dieses Konto bestätigt.')
        open(raw.id)
      } catch (e) {
        if (!networkFailure(e)) throw e
        const matches = kind === 'barcode' ? copies.filter(c => c.equipment.barcode === code) : []
        if (matches.length !== 1) throw new Error('Offline ist diese Kennung nicht eindeutig bekannt. Gespeicherten Artikel manuell auswählen.')
        open(matches[0].equipment); local = true
      }
      setIdentifier(''); setNotice(`${local ? 'Artikel anhand der lokalen Arbeitskopie erkannt; aktuelle Kennungszuordnung nicht bestätigt.' : 'Artikel vom Server erkannt.'} Die Stückzahl separat eingeben; Scans zählen keine Mengen.`)
    } catch (e) { setError(errorText(e)) } finally { locked.current = false; setBusy(false); refocus() }
  }
  async function run(work: () => Promise<WarehouseReceipt | null>) {
    if (locked.current) return; locked.current = true; setBusy(true); setError(''); setNotice('')
    try { const result = await work(); assertCountSelection(scope); if (result) { setReceipt(result); setNotice('Buchung serverseitig bestätigt. Beleg ist auf diesem Gerät gespeichert.') } else setNotice('Klärung abgeschlossen. Gespeicherten Beleg oder Sperrbestätigung prüfen.'); setVersion(v => v + 1); void detail.refetch(); void history.refetch() }
    catch (e) { setError(errorText(e)); setVersion(v => v + 1) } finally { locked.current = false; setBusy(false) }
  }
  return <main className="stockCountPage"><header className="countHeader"><div><h1>Wareneingang & Schadenssperre</h1><p>Vorhandene Artikel mengenbezogen am Lagerort buchen.</p></div></header>
    <section className="countPanel"><h2>Artikel auswählen</h2><FlightcaseEquipmentPicker disabled={busy} selected={id ? [id] : []} add={open} />
      <form className="countActions" onSubmit={e => { e.preventDefault(); void identify() }}><label>Kennungstyp<select disabled={busy} value={kind} onChange={e => setKind(e.target.value as typeof kind)}><option value="barcode">Barcode</option><option value="rfid">RFID</option></select></label><label>Artikelkennung<input ref={input} disabled={busy} value={identifier} maxLength={255} onChange={e => setIdentifier(e.target.value)} /></label><button disabled={busy || !identifier.trim()}>Artikel erkennen</button></form>
      <p>Eine Kennung wählt den Artikel aus. Sie erhöht niemals eine Menge.</p>
      {copies.length > 0 && <details open={!id}><summary>Gespeicherte Arbeitskopien fortsetzen ({copies.length})</summary>{copies.map(c => <p key={c.equipment.id}><button onClick={() => open(c.equipment)}>{c.equipment.name} fortsetzen</button> · Stand {new Date(c.savedAt).toLocaleString('de-DE')}</p>)}</details>}
    </section>
    {(error || storageError) && <p role="alert">{error || storageError}</p>}{notice && <p role="status">{notice}</p>}
    {id && !uuid(id) && <p role="alert">Ungültige Artikelkennung im Link.</p>}
    {id && detail.isFetching && <p role="status">Bestand wird geladen…</p>}
    {detail.error && !offline && <p role="alert">{errorText(detail.error)} <button onClick={() => void detail.refetch()}>Bestand erneut laden</button></p>}
      {pending && <section className="countPanel" aria-label="Offener Buchungsauftrag"><h2>Bestätigung noch offen</h2><p>{pending.command.quantity} Stück · {pending.command.action === 'receive_stock' ? 'Wareneingang' : 'Schadenssperre'}. Dieser genaue Auftrag bleibt erhalten; keine zweite Buchung anlegen.</p><button disabled={busy || !writable} onClick={() => void run(() => warehouseBookings.retry(scope, id))}>Identischen Auftrag erneut senden</button> <button disabled={busy || !writable} onClick={() => setConfirmResolve(true)}>Auftrag verbindlich klären</button></section>}
    {copy && <><section className="countPanel"><h2>{copy.equipment.name}</h2><p>{copy.equipment.barcode || copy.equipment.sku} · Gesamt {copy.stock.quantity_total} · verfügbar {copy.stock.quantity_available} · gesperrt {copy.stock.quantity_blocked}</p><p>Ausgegeben {copy.stock.quantity_outstanding} · im Transport {copy.stock.quantity_in_transit} · vorbereitet {copy.stock.prepared_remaining}</p>
      {offline && <p className="countOffline" role="note">Lokale Arbeitskopie vom {new Date(copy.savedAt).toLocaleString('de-DE')}. Eingaben bleiben gespeichert; eine Buchung ist erst mit Serverbestätigung abgeschlossen.</p>}
      <button disabled={busy || detail.isFetching} onClick={() => void detail.refetch()}>Aktuellen Bestand laden</button>
    </section>
      {writable ? <WarehouseBookingForm key={`${id}:${receipt?.operation_id || ''}`} scope={scope} copy={copy} disabled={disabled} offline={offline} submit={fields => run(() => warehouseBookings.send(scope, copy.stock, fields))} /> : <p>Leserechte: Lagerbuchungen dürfen Lagerbenutzer, Manager und Administratoren erfassen.</p>}
    </>}
    {receipt?.equipment_id === id && <WarehouseBookingReceipt receipt={receipt} locations={copy?.locations || []} />}
    {uuid(id) && <section className="countPanel"><h2>Buchungshistorie</h2>{history.isFetching ? <p>Belege werden geladen…</p> : history.error ? <p role="alert">Belege konnten nicht geladen werden. <button onClick={() => void history.refetch()}>Belege erneut laden</button></p> : history.data && <><p>{history.data.total} Buchungen</p>{history.data.items.map(r => <p key={r.operation_id}><button onClick={() => setReceipt(r)}>{new Date(r.accepted_at).toLocaleString('de-DE')} · {r.action === 'receive_stock' ? 'Wareneingang' : 'Schadenssperre'} · {r.quantity} Stück</button></p>)}<nav className="countActions" aria-label="Belegseiten"><button disabled={historyPage === 1} onClick={() => setHistoryPage(p => p - 1)}>Vorige Belegseite</button><span>Seite {historyPage}</span><button disabled={historyPage * 20 >= history.data.total} onClick={() => setHistoryPage(p => p + 1)}>Nächste Belegseite</button></nav></>}</section>}
    {dialog}
    <ConfirmationDialog isOpen={confirmResolve} title="Offenen Auftrag klären" confirmLabel="Auftrag jetzt klären" busy={busy} danger onClose={() => setConfirmResolve(false)} onConfirm={() => { setConfirmResolve(false); void run(() => warehouseBookings.resolve(scope, id)) }}>
      <p>Die Hauptsoftware sucht zuerst nach einer vorhandenen Bestätigung. Wurde der Auftrag nicht angenommen, sperrt sie ihn dauerhaft. Der lokale Entwurf bleibt erhalten.</p>
    </ConfirmationDialog>
  </main>
}
