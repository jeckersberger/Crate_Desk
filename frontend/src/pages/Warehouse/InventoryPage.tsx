import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { useAuthStore } from '../../stores/authStore'
import { canManageStock } from '../../services/equipmentStock'
import { canMoveStock, locationCatalog } from '../../services/locationStock'
import { countWorkingCopy, type CountWorkingCopy } from '../../services/countWorkingCopy'
import { stockCounts, type CountResolution } from '../../services/stockCounts'
import { rentalError } from '../../services/projectRental'
import type { CountResult } from '../../types/stockCounts'
import { StockCountSetup } from './StockCountSetup'
import { StockCountEditor } from './StockCountEditor'
import { LegacyCountHistory } from './LegacyCountHistory'
import './StockCount.scss'
const networkFailure = (error: unknown) => axios.isAxiosError(error) && (!error.response || error.response.status >= 500)
const countError = (error: unknown) => { const message = rentalError(error); return message === 'Network Error' ? 'Server nicht erreichbar. Gespeicherte Zählwerte bleiben erhalten.' : message }
export default function InventoryPage() {
  const session = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}`)
  return <Content key={session} session={session} />
}
function Content({ session }: { session: string }) {
  const token = useAuthStore(s => s.token), manager = canManageStock(token), writable = canMoveStock()
  const [params, setParams] = useSearchParams(), id = params.get('count') || ''
  const client = useQueryClient(), lock = useRef(false)
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), [success, setSuccess] = useState(''), [refreshFailed, setRefreshFailed] = useState(false)
  const checks = useQuery({ networkMode: 'always', queryKey: ['stock-count-list', session], queryFn: stockCounts.list, retry: false })
  const catalog = useQuery({ queryKey: ['count-catalog', session], queryFn: locationCatalog, retry: false })
  const detail = useQuery({ networkMode: 'always', queryKey: ['stock-count-detail', session, id], queryFn: () => stockCounts.detail(id), enabled: !!id, retry: false })
  const [localCopies, setLocalCopies] = useState<{ copies: CountWorkingCopy[]; invalid: number }>({ copies: [], invalid: 0 })
  useEffect(() => { try { setLocalCopies(countWorkingCopy.list()) } catch (e) { setError(countError(e)) } }, [id])
  const [cached, setCached] = useState<CountWorkingCopy | null>(null), [cacheError, setCacheError] = useState(''), [localVersion, setLocalVersion] = useState(0)
  useEffect(() => { try { setCached(countWorkingCopy.read(id)); setCacheError('') } catch (e) { setCached(null); setCacheError(countError(e)) } }, [id])
  useEffect(() => { if (detail.data && !detail.error && !detail.isFetching) { try { setCached(countWorkingCopy.save(detail.data, catalog.data || countWorkingCopy.read(id)?.locations || [])); setCacheError('') } catch (e) { setCacheError(countError(e)) } } }, [id, detail.data, detail.error, detail.isFetching, catalog.data])
  const current = detail.data || (cached?.detail.check.id === id ? cached.detail : undefined)
  const offlineCopy = !!current && (!!detail.error || !detail.data || detail.fetchStatus === 'paused')
  let pending = false, storageError = '', accepted: CountResult | null = null, resolution: CountResolution | null = null
  try { pending = !!stockCounts.pending(); accepted = stockCounts.accepted(); resolution = stockCounts.resolution() } catch (e) { storageError = countError(e) }
  async function refresh(countId = id) {
    setRefreshFailed(true)
    await client.fetchQuery({ queryKey: ['stock-count-list', session], queryFn: stockCounts.list, staleTime: 0 })
    if (countId) await client.fetchQuery({ queryKey: ['stock-count-detail', session, countId], queryFn: () => stockCounts.detail(countId), staleTime: 0 })
    setRefreshFailed(false)
  }
  async function run(fn: () => Promise<CountResult | null>) {
    if (lock.current) return false
    lock.current = true; setBusy(true); setError(''); setSuccess('')
    try {
      const receipt = await fn()
      if (!receipt) { setSuccess('Buchung serverseitig geklärt und gesperrt. Nicht übernommene Mengen bleiben lokale Entwürfe.'); setLocalVersion(v => v + 1); await refresh(); return true }
      setSuccess(receipt.action === 'complete' ? 'Inventurabschluss bestätigt.' : 'Inventuränderung bestätigt.')
      setParams({ count: receipt.count_id }); await refresh(receipt.count_id)
      await Promise.all([client.invalidateQueries({ queryKey: ['located-stock'] }), client.invalidateQueries({ queryKey: ['equipment-stock'] }), client.invalidateQueries({ queryKey: ['location-selector'] })])
      return true
    } catch (e) { setError(countError(e)); setRefreshFailed(true); return false } finally { lock.current = false; setBusy(false) }
  }
  const disabled = offlineCopy || busy || pending || !!storageError || refreshFailed || !!detail.error || detail.isFetching
  const status = (value: string) => ({ in_progress: 'In Zählung', completed: 'Abgeschlossen', cancelled: 'Abgebrochen' }[value] || value)
  return <main className="stockCountPage"><header><div><h1>Inventur</h1><p>Bestände nach Lagerort zählen und geprüfte Differenzen übernehmen.</p></div><div className="countActions countNoPrint"><button disabled={busy} onClick={() => void refresh().catch(e => setError(countError(e)))}>Inventurdaten neu laden</button>{detail.data?.completion && <button onClick={() => window.print()}>Bericht drucken / als PDF speichern</button>}</div></header>
    {(storageError || error && !(offlineCopy && error === 'Server nicht erreichbar. Gespeicherte Zählwerte bleiben erhalten.')) && <p role="alert">{storageError || error}</p>}{success && <p role="status">{success}</p>}{refreshFailed && !offlineCopy && <p role="alert">Vor weiteren Änderungen aktuelle Inventurdaten neu laden. Bereits bestätigte Buchungen werden nicht erneut ausgeführt.</p>}
    {accepted && (!id || accepted.count_id === id) && <section className="countPanel" aria-label="Gespeicherte Buchungsbestätigung"><p>Auf diesem Gerät zuletzt bestätigt: {accepted.action === 'complete' ? 'Inventurabschluss' : accepted.action === 'measure' ? 'Zählwerte' : accepted.action === 'create' ? 'Inventur angelegt' : accepted.action} · {new Date(accepted.accepted_at).toLocaleString('de-DE')}<br />Buchung {accepted.operation_id} · Benutzer {accepted.actor_id}</p>{accepted.action === 'complete' && <p>{accepted.reason} · {accepted.changes.length} Equipmentbestände abgeglichen.</p>}<button className="countNoPrint" disabled={busy} onClick={() => { setParams({ count: accepted!.count_id }); void refresh(accepted!.count_id).catch(e => setError(countError(e))) }}>Bestätigte Inventur laden</button></section>}
    {resolution?.outcome === 'cancelled' && (!id || resolution.count_id === id) && <section className="countPanel" aria-label="Gespeicherte Klärung"><p>Serverseitig geklärt am {new Date(resolution.resolved_at).toLocaleString('de-DE')}: Diese Buchung wurde nicht übernommen und ist dauerhaft gesperrt. Nicht übernommene Mengen bleiben als lokale Entwürfe zur Prüfung erhalten.</p><small>Buchung {resolution.operation_id}</small></section>}
    {cacheError && <p role="alert">{cacheError}</p>}
    {pending && <section className="countPanel" role="alert"><p>Eine Inventurbuchung ist noch unbestätigt. Die gespeicherten Mengen und Buchungskennungen bleiben unverändert.</p>{writable && <button disabled={busy} onClick={() => void run(stockCounts.retry)}>Gespeicherte Inventurbuchung erneut senden</button>}{writable && <button disabled={busy} onClick={() => void run(stockCounts.resolve)}>Buchungsstatus sicher klären</button>}<p>Die Klärung übernimmt einen vorhandenen Beleg oder sperrt eine nicht angenommene Buchung dauerhaft. Übrige Mengen bleiben zur Prüfung als Entwürfe erhalten.</p></section>}
    {manager && <StockCountSetup disabled={busy || pending || !!storageError || offlineCopy} create={async scope => { await run(() => stockCounts.create(scope)) }} />}
    {!(offlineCopy && networkFailure(checks.error)) && <section className="countPanel countNoPrint"><h2>Gespeicherte Inventuren</h2>{checks.isLoading ? <p>Inventuren werden geladen…</p> : checks.error ? <p role="alert">{countError(checks.error)}</p> : checks.data?.length === 0 ? <p>Noch keine quantitative Inventur vorhanden.</p> : <div className="countTable"><table><thead><tr><th>Bezeichnung</th><th>Beginn</th><th>Status</th><th>Gezählt</th><th>Öffnen</th></tr></thead><tbody>{checks.data?.map(c => <tr key={c.id}><td>{c.notes || c.id.slice(0, 8)}</td><td>{new Date(c.created_at).toLocaleString('de-DE')}</td><td>{status(c.status)}</td><td>{c.measured_line_count} / {c.line_count}</td><td><button disabled={busy} onClick={() => { setParams({ count: c.id }); setRefreshFailed(false); setError(''); setSuccess('') }}>{c.status === 'in_progress' ? 'Zählung fortsetzen' : 'Bericht öffnen'}</button></td></tr>)}</tbody></table></div>}</section>}
    {(checks.error || checks.fetchStatus === 'paused') && <section className="countPanel countNoPrint" aria-label="Lokale Arbeitskopien"><h2>Auf diesem Gerät gespeicherte Inventuren</h2><p>Unvollständige lokale Liste für dieses Konto und diesen Server. Der aktuelle Serverstand ist nicht erreichbar.</p>{localCopies.copies.length === 0 && <p>Keine lesbare Arbeitskopie auf diesem Gerät vorhanden.</p>}{localCopies.invalid > 0 && <p role="alert">{localCopies.invalid} beschädigte Arbeitskopie(n) konnten nicht geöffnet werden.</p>}{localCopies.copies.map(copy => <p key={copy.detail.check.id}>{copy.detail.check.notes || copy.detail.check.id.slice(0, 8)} · Arbeitskopie vom {new Date(copy.saved_at).toLocaleString('de-DE')} <button disabled={busy} onClick={() => setParams({ count: copy.detail.check.id })}>Lokale Zählung fortsetzen</button></p>)}</section>}
    {id && <section className="countPanel"><h2>{current?.check.notes || 'Ausgewählte Inventur'}</h2>{offlineCopy && <p className="countOffline" role="note">Offline-Arbeitskopie · gespeichert {cached ? new Date(cached.saved_at).toLocaleString('de-DE') : 'in dieser Sitzung'}. Zählwerte können lokal erfasst werden. Sollstand und Kennungen sind möglicherweise veraltet; Abschluss erst nach aktueller Serverprüfung.</p>}{detail.isLoading && !current && <p>Zählpositionen werden geladen…</p>}{detail.error && !(offlineCopy && networkFailure(detail.error)) && <p role="alert">{countError(detail.error)}</p>}{current && <><p>{status(current.check.status)} · Stand {current.check.revision} · {current.check.measured_line_count} von {current.check.line_count} Positionen gezählt<br />Begonnen {new Date(current.check.created_at).toLocaleString('de-DE')} · {current.check.created_by}</p>{catalog.error && !(offlineCopy && networkFailure(catalog.error)) && <p role="alert">{cached?.locations.length ? 'Aktueller Lagerortkatalog nicht erreichbar. Bezeichnungen aus der Arbeitskopie werden angezeigt.' : 'Lagerortbezeichnungen konnten nicht geladen werden. Gespeicherte Kennungen werden angezeigt.'}</p>}<StockCountEditor key={`${id}:${current.check.revision}:${localVersion}`} detail={current} catalog={catalog.data || cached?.locations || []} disabled={disabled} measurementDisabled={busy || pending || !!storageError || (!offlineCopy && (refreshFailed || detail.isFetching))} offline={offlineCopy} draftDisabled={busy} manager={manager} writable={writable} run={run} /></>}</section>}
    <LegacyCountHistory session={session} />
  </main>
}
