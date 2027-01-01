import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { useAuthStore } from '../../stores/authStore'
import { canManageStock } from '../../services/equipmentStock'
import { canMoveStock } from '../../services/locationStock'
import { rentalError } from '../../services/projectRental'
import { countSelectionServer } from '../../services/countEquipment'
import { flightcases, savedCase, type SavedCase } from '../../services/flightcases'
import { flightcaseCommands, pendingFlightcase, type CaseAccepted, type PendingCase } from '../../services/flightcaseCommands'
import { flightcaseOwner, assertFlightcaseOwner } from '../../services/flightcaseStorage'
import { caseDraftFields, type CaseDraft } from '../../services/flightcaseDrafts'
import { verifyCaseSnapshot, type CaseReport } from '../../types/flightcases'
import { FlightcaseEditor } from './FlightcaseEditor'
import { FlightcaseReport } from './FlightcaseReport'
import { useDebounced } from '../../hooks/useDebounced'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import './StockCount.scss'
import './Flightcases.scss'
const networkFailure = (e: unknown) => axios.isAxiosError(e) && (!e.response || e.response.status >= 500)
const errorText = (e: unknown) => rentalError(e) === 'Network Error' ? 'Server nicht erreichbar. Lokale Eingaben und Aufträge bleiben erhalten.' : rentalError(e)
export default function FlightcasesPage() {
  const session = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}`)
  return <Content key={`${session}:${countSelectionServer()}`} />
}
function Content() {
  const [scope] = useState(flightcaseOwner), [params, setParams] = useSearchParams(), id = params.get('case') || ''
  const manager = canManageStock(useAuthStore(s => s.token)), writable = canMoveStock(), client = useQueryClient()
  const [search, setSearch] = useState(''), [page, setPage] = useState(1), [active, setActive] = useState('all'), [barcode, setBarcode] = useState(''), [historyPage, setHistoryPage] = useState(1)
  const [mode, setMode] = useState<'template' | 'check' | null>(null), [creating, setCreating] = useState(false), [busy, setBusy] = useState(false), [error, setError] = useState(''), [notice, setNotice] = useState(''), [version, setVersion] = useState(0)
  const [cached, setCached] = useState<SavedCase | null>(null), [copies, setCopies] = useState<SavedCase[]>([]), [accepted, setAccepted] = useState<CaseAccepted | null>(null), [report, setReport] = useState<CaseReport | null>(null)
  const locked = useRef(false)
  const [fencedAt, setFencedAt] = useState(''), [confirmation, setConfirmation] = useState<'resolve' | 'archive' | null>(null)
  const term = useDebounced(search)
  const list = useQuery({ queryKey: ['flightcases', scope, term, page, active], queryFn: () => flightcases.list(scope, term, page, active), networkMode: 'always', retry: false, gcTime: 0 })
  const detail = useQuery({ queryKey: ['flightcase', scope, id], queryFn: () => flightcases.snapshot(scope, id), enabled: !!id, networkMode: 'always', retry: false, gcTime: 0 })
  const history = useQuery({ queryKey: ['flightcase-history', scope, id, historyPage], queryFn: () => flightcases.history(scope, id, historyPage), enabled: !!id, networkMode: 'always', retry: false, gcTime: 0 })
  useEffect(() => { let alive = true; void (async () => { const copy = id ? savedCase(scope, id) : null; if (copy) await verifyCaseSnapshot(copy.snapshot); const local = flightcases.local(scope); const proofs = await Promise.allSettled(local.map(c => verifyCaseSnapshot(c.snapshot))); const receipt = await flightcaseCommands.accepted(scope); const resolution = await flightcaseCommands.resolution(scope); assertFlightcaseOwner(scope); if (alive) { setCached(copy); setCopies(local.filter((_, i) => proofs[i].status === 'fulfilled'));  setAccepted(receipt); setFencedAt(resolution?.outcome === 'cancelled' ? resolution.resolved_at : '') } })().catch(e => { if (alive) setError(errorText(e)) }); return () => { alive = false } }, [scope, id, version, detail.data])
  useEffect(() => { const changed = () => setVersion(v => v + 1); window.addEventListener('storage', changed); return () => window.removeEventListener('storage', changed) }, [])
  let pending: PendingCase | null = null, storageError = ''
  try { pending = pendingFlightcase(scope) } catch (e) { storageError = errorText(e) }
  const current = detail.error && !networkFailure(detail.error) ? undefined : detail.data || (cached?.snapshot.case.id === id ? cached.snapshot : undefined)
  const offline = !!current && (!detail.data || !!detail.error), disabled = busy || !!pending || !!storageError
  const selectedReport = report?.case_id === id ? report : accepted?.pending.kind === 'check' && (accepted.receipt as CaseReport).case_id === id ? accepted.receipt as CaseReport : null
  function open(next: string) { setParams({ case: next }); setMode(null); setCreating(false); setHistoryPage(1); setReport(null); setError(''); setNotice('') }
  async function run(work: () => Promise<CaseAccepted | null>) {
    if (locked.current) return; locked.current = true; setBusy(true); setError('')
    try {
      const original = pendingFlightcase(scope)
      const result = await work(); assertFlightcaseOwner(scope)
      if (result) { setAccepted(result); setMode(null); setCreating(false); const caseId = result.receipt.snapshot.case.id; setParams({ case: caseId }); setNotice(result.pending.kind === 'check' ? 'Prüfbericht serverseitig bestätigt.' : 'Flightcase-Änderung serverseitig bestätigt.') }
      else { const resolved = await flightcaseCommands.resolution(scope); setNotice(resolved?.outcome === 'cancelled' && resolved.operation_id === original?.command.operation_id ? 'Auftrag serverseitig gesperrt und nicht übernommen. Der lokale Entwurf bleibt erhalten. Vor einem neuen Auftrag den aktuellen Stand laden und den Entwurf prüfen.' : 'Kein offener Auftrag mehr vorhanden. Gespeicherte Bestätigung und Verlauf prüfen.') }
      setVersion(v => v + 1)
      await Promise.all([client.invalidateQueries({ queryKey: ['flightcases'] }), client.invalidateQueries({ queryKey: ['flightcase'] }), client.invalidateQueries({ queryKey: ['flightcase-history'] })])
    } catch (e) { try { assertFlightcaseOwner(scope); setError(errorText(e)); setVersion(v => v + 1) } catch { /* Obsolete session cannot update the new view. */ } }
    finally { locked.current = false; setBusy(false) }
  }
  async function submit(draft: CaseDraft) { await run(() => flightcaseCommands.send(scope, draft.mode === 'check' ? 'check' : draft.snapshot ? 'replace' : 'create', draft.snapshot, caseDraftFields(draft))) }
  function confirmAction() {
    const action = confirmation
    setConfirmation(null)
    if (action === 'resolve') { void run(() => flightcaseCommands.resolve(scope)); return }
    if (action === 'archive' && current) void run(() => flightcaseCommands.send(scope, 'archive', current, {}))
  }
  return <main className="stockCountPage flightcasesPage"><header className="countNoPrint"><div><h1>Flightcases</h1><Link to="/warehouse/flightcases/dispatches">Case-Ausgaben und Rücknahmen</Link><p>Sollinhalt verwalten, tatsächliche Mengen prüfen und Prüfberichte aufbewahren.</p></div>{manager && <button disabled={disabled} onClick={() => { setCreating(true); setMode('template') }}>Flightcase anlegen</button>}</header>
    {(error || storageError) && <p role="alert" className="countNoPrint">{storageError || error}</p>}{notice && <p role="status" className="countNoPrint">{notice}</p>}
    {pending && <section className="countPanel countNoPrint"><h2>Unbestätigter Auftrag</h2><p>Der gespeicherte Auftrag bleibt unverändert, bis eine passende Bestätigung oder eine dauerhafte serverseitige Sperre vorliegt.</p><div className="countActions"><button disabled={busy} onClick={() => void run(() => flightcaseCommands.retry(scope))}>{pending.resolving ? 'Klärung erneut abrufen' : 'Gespeicherten Auftrag erneut senden'}</button><button disabled={busy} onClick={() => setConfirmation('resolve')}>Auftragsstatus sicher klären</button></div></section>}
    {fencedAt && <p className="countNoPrint countOffline">Letzte Auftragsklärung: Nicht übernommener Auftrag dauerhaft gesperrt am {new Date(fencedAt).toLocaleString('de-DE')}. Der Entwurf blieb erhalten.</p>}
    {accepted && <p className="countNoPrint">Letzter bestätigter Beleg auf diesem Gerät: {accepted.receipt.snapshot.case.name} · {new Date(accepted.receipt.accepted_at).toLocaleString('de-DE')} <button disabled={busy} onClick={() => open(accepted.receipt.snapshot.case.id)}>Bestätigten Beleg öffnen</button></p>}
    <section className="countPanel countNoPrint"><h2>Flightcase auswählen</h2><form onSubmit={e => { e.preventDefault(); if (!barcode.trim() || busy) return; setBusy(true); void flightcases.resolve(scope, barcode).then(v => { assertFlightcaseOwner(scope); open(v.case.id); setBarcode('') }).catch(e => setError(errorText(e))).finally(() => setBusy(false)) }}><div className="countActions"><label>Flightcase exakt per Barcode<input value={barcode} maxLength={255} onChange={e => setBarcode(e.target.value)} /></label><button disabled={busy || !barcode.trim()}>Flightcase-Barcode öffnen</button></div></form>
      <div className="countFields"><label>Flightcases suchen<input value={search} maxLength={200} onChange={e => { setSearch(e.target.value); setPage(1) }} /></label><label>Anzeige<select value={active} onChange={e => { setActive(e.target.value); setPage(1) }}><option value="all">Aktive und archivierte</option><option value="true">Aktive</option><option value="false">Archivierte</option></select></label></div>
      {list.isFetching ? <p>Flightcases werden geladen…</p> : list.error ? <p role="alert">{errorText(list.error)} <button onClick={() => void list.refetch()}>Liste erneut laden</button></p> : list.data && <><p>{list.data.total} Flightcases · Seite {page} von {Math.max(1, Math.ceil(list.data.total / 20))}</p><div className="countTable"><table><thead><tr><th>Bezeichnung</th><th>Barcode</th><th>Status</th><th /></tr></thead><tbody>{list.data.items.map(c => <tr key={c.id}><td>{c.name}</td><td>{c.barcode}</td><td>{c.is_active ? 'Aktiv' : 'Archiviert'}</td><td><button disabled={busy} onClick={() => open(c.id)}>Öffnen</button></td></tr>)}</tbody></table></div>{!list.data.total && <p>Keine Flightcases gefunden.</p>}<nav className="countActions"><button disabled={page === 1} onClick={() => setPage(page - 1)}>Vorige Flightcase-Seite</button><button disabled={page * 20 >= list.data.total} onClick={() => setPage(page + 1)}>Nächste Flightcase-Seite</button></nav></>}
      {list.error && <div><h3>Lokale Arbeitskopien dieses Kontos</h3><p>Keine vollständige Serverliste. Bereits heruntergeladene Vorlagen können offline geprüft werden.</p>{!copies.length && <p>Keine lesbare Arbeitskopie vorhanden.</p>}{copies.map(c => <p key={c.snapshot.case.id}>{c.snapshot.case.name} · {new Date(c.saved_at).toLocaleString('de-DE')} <button onClick={() => open(c.snapshot.case.id)}>Lokale Prüfung öffnen</button></p>)}</div>}
    </section>
    {id && !creating && <section className="countPanel countNoPrint"><h2>{current?.case.name || 'Flightcase laden'}</h2>{detail.isFetching && !current && <p>Inhaltsvorlage wird geladen…</p>}{detail.error && !offline && <p role="alert">{errorText(detail.error)}</p>}{offline && <p className="countOffline">Lokale Arbeitskopie vom {cached ? new Date(cached.saved_at).toLocaleString('de-DE') : 'letzten Abruf'}. Inhalt und Kennungen können veraltet sein. Mengen werden lokal gespeichert; Bestätigung erst durch den Server.</p>}{current && <><p>Barcode {current.case.barcode} · Stand {current.case.revision} · {current.items.length} Sollpositionen · {current.case.is_active ? 'Aktiv' : 'Archiviert'}</p><p>{current.case.description}</p><p><Link to={`/warehouse/flightcases/dispatches?case=${current.case.id}`}>Projektzuordnung, Ausgaberegeln und Case-Ausgabe öffnen</Link></p><div className="countActions"><button disabled={busy} onClick={() => void detail.refetch()}>Aktuellen Stand laden</button>{writable && current.case.is_active && <button disabled={disabled} onClick={() => setMode('check')}>Inhalt prüfen / fortsetzen</button>}{manager && current.case.is_active && <button disabled={disabled} onClick={() => setMode('template')}>Sollinhalt bearbeiten</button>}{manager && current.case.is_active && <button disabled={disabled || offline} onClick={() => setConfirmation('archive')}>Flightcase archivieren</button>}</div>{!mode && <div className="countTable"><table><thead><tr><th>Sollinhalt</th><th>Menge</th></tr></thead><tbody>{current.items.map(i => <tr key={i.equipment_id}><td>{i.name}<small className="countArticleCode">{i.barcode}</small></td><td>{i.quantity}</td></tr>)}</tbody></table></div>}</>}</section>}
    {mode && (creating || current) && <FlightcaseEditor key={`${creating ? 'new' : id}:${mode}`} scope={scope} mode={mode} snapshot={creating ? null : current!} disabled={disabled || (mode === 'template' ? !manager : !writable)} submit={submit} cancel={() => { setMode(null); setCreating(false) }} />}
    {selectedReport && <FlightcaseReport report={selectedReport} />}
    {id && <section className="countPanel countNoPrint"><h2>Prüfverlauf</h2>{history.isFetching ? <p>Prüfberichte werden geladen…</p> : history.error ? <p role="alert">{errorText(history.error)} <button onClick={() => void history.refetch()}>Verlauf erneut laden</button></p> : history.data && <>{!history.data.total && <p>Noch keine bestätigten Prüfberichte.</p>}{history.data.items.map(r => <p key={r.id}>{new Date(r.accepted_at).toLocaleString('de-DE')} · {r.status === 'complete' ? 'Vollständig' : 'Abweichungen / offen'} <button onClick={() => setReport(r)}>Prüfbericht öffnen</button></p>)}<p>{history.data.total} Berichte · Seite {historyPage}</p><div className="countActions"><button disabled={historyPage === 1} onClick={() => setHistoryPage(historyPage - 1)}>Vorige Berichtsseite</button><button disabled={historyPage * 20 >= history.data.total} onClick={() => setHistoryPage(historyPage + 1)}>Nächste Berichtsseite</button></div></>}</section>}
    <ConfirmationDialog isOpen={confirmation !== null} title={confirmation === 'resolve' ? 'Offenen Auftrag klären' : 'Flightcase archivieren'} confirmLabel={confirmation === 'resolve' ? 'Status jetzt klären' : 'Flightcase archivieren'} danger={confirmation === 'archive'} busy={busy} onClose={() => setConfirmation(null)} onConfirm={confirmAction}>
      <p>{confirmation === 'resolve' ? 'Die vorhandene Bestätigung wird abgerufen. Wurde der Auftrag nicht angenommen, wird er dauerhaft gesperrt. Der lokale Entwurf bleibt erhalten.' : `Das Flightcase „${current?.case.name || ''}“ wird archiviert. Vorlagen und Prüfberichte bleiben erhalten.`}</p>
    </ConfirmationDialog>
  </main>
}
