import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { useAuthStore } from '../../stores/authStore'
import { countSelectionServer } from '../../services/countEquipment'
import { canManageStock } from '../../services/equipmentStock'
import { canMoveStock } from '../../services/locationStock'
import { rentalError } from '../../services/projectRental'
import { caseDispatches, readDispatchCase } from '../../services/caseDispatches'
import { caseDispatchCommands, pendingDispatch, dispatchCountNeedsReview, type DispatchAccepted } from '../../services/caseDispatchCommands'
import { assertDispatchOwner, dispatchOwner } from '../../services/caseDispatchStorage'
import { loadDispatchResources, savedDispatchResources } from '../../services/caseDispatchResources'
import { dispatchStatuses, type DispatchReceipt } from '../../types/caseDispatch'
import { CaseDispatchCasePicker } from './CaseDispatchCasePicker'
import { CaseDispatchPlan } from './CaseDispatchPlan'
import { CaseDispatchPolicy } from './CaseDispatchPolicy'
import { CaseDispatchCheck } from './CaseDispatchCheck'
import { CaseDispatchMovement } from './CaseDispatchMovement'
import { CaseDispatchDecisionView, CaseDispatchReport } from './CaseDispatchReport'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import './StockCount.scss'
const unavailable = (e: unknown) => axios.isAxiosError(e) && (!e.response || e.response.status >= 500)
export default function CaseDispatchesPage() {
  const session = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}`)
  return <Content key={`${session}:${countSelectionServer()}`} />
}
function Content() {
  const [scope] = useState(dispatchOwner), [params, setParams] = useSearchParams(), id = params.get('dispatch') || '', caseId = params.get('case') || '', projectId = params.get('project') || ''
  const manager = canManageStock(useAuthStore(s => s.token)), writable = canMoveStock(), client = useQueryClient(), lock = useRef(false)
  const [journalTick, setJournalTick] = useState(0), [page, setPage] = useState(1), [historyPage, setHistoryPage] = useState(1), [version, setVersion] = useState(0), [mode, setMode] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState(''), [notice, setNotice] = useState('')
  const [confirmation, setConfirmation] = useState<'resolve' | 'prepare' | 'cancel' | null>(null)
  const [accepted, setAccepted] = useState<DispatchAccepted | null>(null), [report, setReport] = useState<DispatchReceipt | null>(null)
  const list = useQuery({ queryKey: ['case-dispatch-list', scope, page, caseId, projectId], queryFn: () => caseDispatches.list(scope, page, caseId || undefined, projectId || undefined), retry: false, networkMode: 'always', gcTime: 0 })
  const copies = useQuery({ queryKey: ['case-dispatch-copies', scope, version], queryFn: () => caseDispatches.copies(scope), networkMode: 'always', retry: false, gcTime: 0 })
  const detail = useQuery({ queryKey: ['case-dispatch-detail', scope, id, version], enabled: !!id, networkMode: 'always', retry: false, gcTime: 0, queryFn: async () => {
    try { return { dispatch: await caseDispatches.detail(scope, id), offline: false, saved_at: '' } } catch (e) { if (!unavailable(e)) throw e; const local = await caseDispatches.local(scope, id); if (!local) throw e; return { ...local, offline: true } }
  } })
  const d = detail.data?.dispatch, selectedCase = d?.case_id || caseId
  const template = useQuery({ queryKey: ['case-dispatch-template', scope, selectedCase, version], enabled: !!selectedCase, retry: false, networkMode: 'always', gcTime: 0, queryFn: async () => {
    try { return await caseDispatches.case(scope, selectedCase) } catch (e) { if (!unavailable(e)) throw e; const local = readDispatchCase(scope, selectedCase); if (!local) throw e; await caseDispatches.verifyCase(local); return local }
  } })
  const resources = useQuery({ queryKey: ['case-dispatch-resources', scope, d?.id, d?.revision, version], enabled: !!d && ['prepared', 'checked_out'].includes(d.status), retry: false, networkMode: 'always', gcTime: 0, queryFn: async () => {
    try { return await loadDispatchResources(scope, d!) } catch (e) { if (!unavailable(e)) throw e; const local = savedDispatchResources(scope, d!); if (!local) throw e; return local }
  } })
  const history = useQuery({ queryKey: ['case-dispatch-history', scope, id, historyPage, version], enabled: !!id, queryFn: () => caseDispatches.history(scope, id, historyPage), retry: false, networkMode: 'always', gcTime: 0 })
  useEffect(() => { let alive = true; void caseDispatchCommands.accepted(scope).then(v => { if (alive) setAccepted(v) }).catch(e => { if (alive) setError(rentalError(e)) }); return () => { alive = false } }, [scope, version, journalTick])
  useEffect(() => { const changed = (e: StorageEvent) => { if (e.key?.startsWith('case-dispatch:') && /:(pending|latest|resolution)$|:draft:check:/.test(e.key)) setJournalTick(v => v + 1) }; const local = () => setJournalTick(v => v + 1); window.addEventListener('storage', changed); window.addEventListener('case-dispatch-draft', local); return () => { window.removeEventListener('storage', changed); window.removeEventListener('case-dispatch-draft', local) } }, [])
  let pending: ReturnType<typeof pendingDispatch> = null, storageError = '', changedCount = false; try { pending = pendingDispatch(scope); changedCount = !!d && dispatchCountNeedsReview(scope, d) } catch (e) { storageError = rentalError(e) }
  const disabled = busy || !!pending || !!storageError
  function open(next: string) { setParams({ ...(caseId ? { case: caseId } : {}), ...(projectId ? { project: projectId } : {}), dispatch: next }); setMode(''); setReport(null); setHistoryPage(1) }
  async function run(work: () => ReturnType<typeof caseDispatchCommands.send>) {
    if (lock.current) return; lock.current = true; setBusy(true); setError('')
    try { const result = await work(); assertDispatchOwner(scope); if (result) { setAccepted(result); setReport(result.receipt); setMode(''); if (result.receipt.dispatch) open(result.receipt.dispatch.id); setNotice('Serverbestätigung geprüft und dauerhaft gespeichert.'); setReport(result.receipt) } else setNotice('Auftragsklärung abgeschlossen. Einen gesperrten Auftrag nicht erneut buchen; den erhaltenen Entwurf mit aktuellem Stand prüfen.'); setVersion(v => v + 1); void client.invalidateQueries({ queryKey: ['case-dispatch-list'] }) }
    catch (e) { try { assertDispatchOwner(scope); setError(rentalError(e)); setVersion(v => v + 1) } catch { /* Old session cannot change this view. */ } }
    finally { lock.current = false; setBusy(false) }
  }
  function simple(action: 'prepare' | 'cancel') { if (d) setConfirmation(action) }
  function confirmAction() {
    const action = confirmation
    setConfirmation(null)
    if (action === 'resolve') { void run(() => caseDispatchCommands.resolve(scope)); return }
    if (!d || !action) return
    void run(() => caseDispatchCommands.send(scope, { action, target: d.id, before: d, snapshot: null, policy: null, stocks: [] }, { action, expected_revision: d.revision }))
  }
  const shown = report || (accepted?.receipt.dispatch?.id === id ? accepted.receipt : null)
  return <main className="stockCountPage"><header><div><Link to="/warehouse/flightcases">← Flightcases</Link><h1>Case-Ausgaben</h1><p>Projektmengen zuordnen, Inhalt prüfen, gemeinsam ausgeben und vollständig zurücknehmen.</p></div></header>
    {(error || storageError) && <p role="alert">{storageError || error}</p>}{notice && <p role="status">{notice}</p>}
    {pending && <section className="countPanel"><h2>Unbestätigter Case-Auftrag</h2><p>Die unveränderte Buchung bleibt gespeichert. Eine fehlende Antwort bestätigt weder Annahme noch Ablehnung.</p><div className="countActions"><button disabled={busy} onClick={() => void run(() => caseDispatchCommands.retry(scope))}>Gespeicherten Auftrag erneut prüfen</button><button disabled={busy} onClick={() => setConfirmation('resolve')}>Auftragsstatus sicher klären</button></div></section>}
    <section className="countPanel"><h2>Ausgaben im Überblick</h2>{list.isFetching ? <p>Ausgaben werden geladen…</p> : list.error ? <p role="alert">{rentalError(list.error)} <button onClick={() => void list.refetch()}>Liste erneut laden</button></p> : list.data && <><p>{list.data.total} Ausgaben · Seite {page}</p><div className="countTable"><table><thead><tr><th>Case</th><th>Stand</th><th>Offene Stücke</th><th>Behälter</th><th /></tr></thead><tbody>{list.data.items.map(row => <tr key={row.id}><td>{row.snapshot.case.name}</td><td>{dispatchStatuses[row.status]}</td><td>{row.lines.reduce((n, l) => n + l.outstanding, 0)}</td><td>{row.container_returned ? 'Zurück' : 'Nicht zurückgemeldet'}</td><td><button onClick={() => open(row.id)}>Ausgabe öffnen</button></td></tr>)}</tbody></table></div><div className="countActions"><button disabled={page === 1} onClick={() => setPage(page - 1)}>Vorige Ausgabeseite</button><button disabled={page * 20 >= list.data.total} onClick={() => setPage(page + 1)}>Nächste Ausgabeseite</button></div>{!list.data.total && <p>Noch keine Case-Ausgaben.</p>}</>}
      {list.error && <><h3>Lokale Arbeitskopien dieses Kontos</h3>{copies.data?.map(c => <p key={c.dispatch.id}>{c.dispatch.snapshot.case.name} · {new Date(c.saved_at).toLocaleString('de-DE')} <button onClick={() => open(c.dispatch.id)}>Lokale Ausgabe öffnen</button></p>)}</>}
      {!selectedCase && <p><Link to="/warehouse/flightcases">Flightcase für neue Ausgabe auswählen</Link></p>}
    </section>
    {!id && <CaseDispatchCasePicker scope={scope} choose={next => { setParams({ case: next, ...(projectId ? { project: projectId } : {}) }); setMode('create') }} />}
    {template.error && <p role="alert">{rentalError(template.error)}</p>}{detail.error && <p role="alert">{rentalError(detail.error)}</p>}
    {template.data && <section className="countPanel"><h2>{template.data.snapshot.case.name}</h2><p>{template.data.policy.case_type} · {template.data.snapshot.items.length} Sollpositionen</p><div className="countActions">{manager && <><button disabled={disabled} onClick={() => { setMode('create'); setReport(null) }}>Neue Projektzuordnung</button><button disabled={disabled} onClick={() => setMode('policy')}>Ausgaberegeln bearbeiten</button></>}<Link to={`/warehouse/flightcases?case=${selectedCase}`}>Sollinhalt verwalten</Link></div></section>}
    {d && <section className="countPanel"><h2>{d.snapshot.case.name} · {dispatchStatuses[d.status]}</h2><p><Link to={`/projects/${d.project_id}?tab=packing`}>Zugehöriges Projekt öffnen</Link> · Stand {d.revision} · Behälter {d.container_returned ? 'zurückgemeldet' : 'noch nicht zurückgemeldet'}</p>{detail.data?.offline && <p className="countOffline">Lokale Arbeitskopie vom {new Date(detail.data.saved_at).toLocaleString('de-DE')}. Eingaben bleiben erhalten; eine Buchung gilt erst nach geprüfter Serverbestätigung.</p>}<p>{d.notes}</p><div className="countActions"><button disabled={busy} onClick={() => setVersion(v => v + 1)}>Aktuellen Stand laden</button>{writable && d.status === 'draft' && <><button disabled={disabled} onClick={() => setMode('replace')}>Zuordnung ändern</button><button disabled={disabled} onClick={() => simple('prepare')}>Case verbindlich vorbereiten</button></>}{writable && ['draft', 'prepared'].includes(d.status) && <button disabled={disabled} onClick={() => simple('cancel')}>Ausgabe abbrechen</button>}{writable && d.status === 'prepared' && <button disabled={disabled} onClick={() => setMode('check')}>Inhalt zählen / Prüfung fortsetzen</button>}</div></section>}
    {mode === 'policy' && template.data && <CaseDispatchPolicy key={`policy:${selectedCase}:${accepted?.receipt.operation_id}`} scope={scope} data={template.data} disabled={disabled || !manager} run={run} />}
    {['create', 'replace'].includes(mode) && template.data && <CaseDispatchPlan key={`${mode}:${selectedCase}:${id}`} scope={scope} data={template.data} before={mode === 'replace' ? d : undefined} project={projectId ? { id: projectId, name: `Projekt ${projectId.slice(0, 8)}` } : d ? { id: d.project_id, name: `Projekt ${d.project_id.slice(0, 8)}` } : null} disabled={disabled || (mode === 'create' ? !manager : !writable)} run={run} />}
    {d?.status === 'prepared' && <CaseDispatchDecisionView dispatch={d} />}
    {mode === 'check' && d?.status === 'prepared' && <CaseDispatchCheck key={`check:${d.id}:${accepted?.receipt.operation_id}`} scope={scope} dispatch={d} disabled={disabled || !writable} run={run} />}
    {resources.error && <p role="alert">Lagerstand nicht verfügbar: {rentalError(resources.error)} <button onClick={() => void resources.refetch()}>Bestände erneut laden</button></p>}
    {d?.status === 'prepared' && changedCount && <p role="alert">Lokale Zählwerte oder Kennungen unterscheiden sich von der bestätigten Inhaltsprüfung. Inhalt erneut prüfen; die Ausgabe bleibt gesperrt.</p>}
    {d && resources.data && (d.status === 'checked_out' || d.status === 'prepared' && !!d.check) && <CaseDispatchMovement key={`${d.id}:${d.status}:${accepted?.receipt.operation_id}`} scope={scope} dispatch={d} resources={resources.data} disabled={disabled || !writable || d.status === 'prepared' && changedCount} run={run} />}
    {shown && <CaseDispatchReport receipt={shown} accepted={accepted} scope={scope} projectName={shown.dispatch ? `Projekt ${shown.dispatch.project_id.slice(0, 8)}` : 'Case'} />}
    {id && <section className="countPanel"><h2>Belegverlauf</h2>{history.isFetching ? <p>Belege werden geladen…</p> : history.error ? <p role="alert">{rentalError(history.error)}</p> : history.data && <>{history.data.items.map(r => <p key={r.operation_id}>{new Date(r.accepted_at).toLocaleString('de-DE')} · {r.dispatch ? dispatchStatuses[r.dispatch.status] : 'Regeländerung'} <button onClick={() => { setReport(r); void caseDispatchCommands.accepted(scope, r.operation_id).then(setAccepted).catch(e => setError(rentalError(e))) }}>Beleg öffnen</button></p>)}<p>{history.data.total} Belege · Seite {historyPage}</p><div className="countActions"><button disabled={historyPage === 1} onClick={() => setHistoryPage(historyPage - 1)}>Vorige Belegseite</button><button disabled={historyPage * 20 >= history.data.total} onClick={() => setHistoryPage(historyPage + 1)}>Nächste Belegseite</button></div></>}</section>}
    <ConfirmationDialog isOpen={confirmation !== null} title={confirmation === 'resolve' ? 'Offenen Auftrag klären' : confirmation === 'prepare' ? 'Case vorbereiten' : 'Ausgabe abbrechen'} confirmLabel={confirmation === 'resolve' ? 'Status jetzt klären' : confirmation === 'prepare' ? 'Case vorbereiten' : 'Ausgabe abbrechen'} danger={confirmation === 'cancel'} busy={busy} onClose={() => setConfirmation(null)} onConfirm={confirmAction}>
      <p>{confirmation === 'resolve' ? 'Die vorhandene Bestätigung wird abgerufen. Wurde der Auftrag nicht angenommen, wird er dauerhaft serverseitig gesperrt.' : confirmation === 'prepare' ? 'Die Zuordnung wird mit der aktuellen Inhaltsvorlage und den geltenden Ausgaberegeln verbindlich vorbereitet.' : 'Die Ausgabe wird abgebrochen und ihre gebundenen Mengen werden wieder freigegeben.'}</p>
    </ConfirmationDialog>
  </main>
}
