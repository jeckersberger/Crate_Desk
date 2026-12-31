import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Modal } from '../../components/Modal/Modal'
import { SignatureCanvas } from '../../components/SignatureCanvas/SignatureCanvas'
import { HandoverReport } from '../Projects/tabs/HandoverReport'
import { dispatchStatuses, requirementLabels, type CaseDispatch, type DispatchReceipt } from '../../types/caseDispatch'
import type { DispatchAccepted } from '../../services/caseDispatchCommands'
import { caseDispatchHandover } from '../../services/caseDispatchHandover'
import { assertDispatchOwner, type DispatchOwner } from '../../services/caseDispatchStorage'
import type { HandoverProtocol } from '../../types/handoverProtocol'
import '../Projects/tabs/HandoverTab.scss'
import { DamageRepairOffers } from '../Equipment/DamageRepairOffer'
import { rentalError } from '../../services/projectRental'
export function CaseDispatchDecisionView({ dispatch: d }: { dispatch: CaseDispatch }) {
  const report = d.check; if (!report) return <p>Noch keine bestätigte Inhaltsprüfung für diese Ausgabe.</p>
  const reasons: Record<string, string> = { uncounted: 'Noch nicht gezählt', binding: 'Gezählte Menge stimmt nicht mit der Zuordnung überein', missing: 'Sollinhalt fehlt teilweise', ok: 'Inhalt stimmt', observation: 'Zusätzliche oder nicht zugeordnete Kennung' }
  return <section className="countPanel" aria-label="Bestätigte Ausgabebewertung"><h2>{report.eligible ? 'Inhaltsprüfung erlaubt die Ausgabe' : 'Ausgabe durch Inhaltsprüfung gesperrt'}</h2><p>Geprüft {new Date(report.accepted_at).toLocaleString('de-DE')} · Ausgabestand {report.dispatch_revision}. Lagerbestände und Zuordnung werden bei der Buchung erneut geprüft.</p><div className="countTable"><table><thead><tr><th>Artikel / Kennung</th><th>Regel</th><th>Soll</th><th>Gebunden</th><th>Gezählt</th><th>Bewertung</th></tr></thead><tbody>{report.decisions.map((r, i) => <tr key={`${r.code}:${i}`}><td>{d.snapshot.items.find(e => e.equipment_id === r.equipment_id)?.name || (r.code.startsWith('observation:') ? report.observations[Number(r.code.split(':')[1])]?.value : r.equipment_id.slice(0, 8))}</td><td>{requirementLabels[r.requirement_level]}</td><td>{r.expected_quantity}</td><td>{r.bound_quantity}</td><td>{r.actual_quantity === null ? 'Nicht gezählt' : r.actual_quantity}</td><td>{r.severity === 'blocker' ? 'Gesperrt: ' : r.severity === 'warning' ? 'Warnung: ' : r.severity === 'info' ? 'Hinweis: ' : ''}{reasons[r.code.split(':')[0]] || 'Prüfhinweis'}</td></tr>)}</tbody></table></div><details><summary>Technische Prüfangaben</summary><p>Prüfung {report.id}<br />SHA-256 {report.sha256}</p></details></section>
}
export function CaseDispatchReport({ receipt: r, accepted, scope, projectName }: { receipt: DispatchReceipt; accepted: DispatchAccepted | null; scope: DispatchOwner; projectName: string }) {
  const [signature, setSignature] = useState(false), [busy, setBusy] = useState(false), [error, setError] = useState(''), [protocol, setProtocol] = useState<HandoverProtocol | null>(null), [pending, setPending] = useState(false)
  const journal = accepted?.receipt.operation_id === r.operation_id && accepted.events.length > 0 ? accepted : null
  useEffect(() => { let alive = true; setProtocol(null); setPending(false); if (journal) void caseDispatchHandover.saved(scope, r, journal.events).then(saved => { assertDispatchOwner(scope); if (alive) { setProtocol(saved?.protocol || null); setPending(!!saved && !saved.protocol) } }).catch(e => { if (alive) setError(rentalError(e)) }); return () => { alive = false } }, [scope, r, journal])
  async function finish(signature?: string) { if (!journal || busy) return; setBusy(true); setError(''); try { const p = await caseDispatchHandover.finalize(scope, r, journal.events, signature); assertDispatchOwner(scope); setProtocol(p); setPending(false) } catch (e) { setError(rentalError(e)); setPending(true) } finally { setBusy(false) } }
  const labels = { policy: 'Ausgaberegeln gespeichert', create: 'Ausgabeentwurf angelegt', replace: 'Zuordnung geändert', prepare: 'Case vorbereitet', check: 'Inhaltsprüfung gespeichert', checkout: 'Case-Ausgabe gebucht', return: 'Case-Rückgabe gebucht', cancel: 'Case-Ausgabe abgebrochen' }
  return <section className="countPanel" aria-label="Bestätigter Case-Beleg"><h2>{labels[r.action]}</h2><p>{new Date(r.accepted_at).toLocaleString('de-DE')} · {r.dispatch?.snapshot.case.name || r.policy?.case_type}</p>{r.dispatch && <p>{dispatchStatuses[r.dispatch.status]} · Behälter {r.dispatch.container_returned ? 'zurück' : 'noch nicht zurückgemeldet'} · {r.dispatch.lines.reduce((n, l) => n + l.outstanding, 0)} Stück offen</p>}
    {r.movements.length > 0 && <div className="countTable"><table><thead><tr><th>Artikel</th><th>Menge</th><th>Verfügbar vorher → nachher</th><th>Gesperrt vorher → nachher</th><th>Ausgegeben vorher → nachher</th></tr></thead><tbody>{r.movements.map(m => <tr key={m.equipment_id}><td>{r.dispatch?.snapshot.items.find(i => i.equipment_id === m.equipment_id)?.name || m.equipment_id.slice(0, 8)}</td><td>{m.quantity}{m.disposition === 'damaged' ? ' beschädigt' : ''}</td><td>{m.before.quantity_available} → {m.after.quantity_available}</td><td>{m.before.quantity_blocked} → {m.after.quantity_blocked}</td><td>{m.before.quantity_outstanding} → {m.after.quantity_outstanding}</td></tr>)}</tbody></table></div>}
    <DamageRepairOffers recorded damages={r.action === 'return' ? r.movements.filter(m => m.disposition === 'damaged').map(m => ({ id: m.result.operation_id, equipment_id: m.equipment_id, quantity: m.quantity, notes: '', name: r.dispatch?.snapshot.items.find(i => i.equipment_id === m.equipment_id)?.name })) : []} />
    <p>Unveränderlicher historischer Beleg. Aktuelle Bestände können inzwischen abweichen.</p>
    <details><summary>Technische Belegangaben</summary><p>Auftrag {r.operation_id}<br />Gebucht durch {r.actor_id}<br />SHA-256 {r.sha256}</p></details>
    {r.dispatch && <Link to={`/projects/${r.dispatch.project_id}?tab=handovers`}>Übergabeprotokolle im Projekt öffnen</Link>}
    {r.action === 'return' && !r.movements.length && <p>Reine Behälterrückgabe: keine zusätzliche Mengenbewegung und kein künstliches Übergabeereignis.</p>}
    {error && <p role="alert">{error}</p>}
    {journal && !protocol && <div className="countActions">{pending ? <button disabled={busy} onClick={() => void finish()}>Gespeicherten Übergabeabschluss erneut prüfen</button> : <><button disabled={busy} onClick={() => setSignature(true)}>Case-Übergabe unterschreiben</button><button disabled={busy} onClick={() => void finish()}>Case-Übergabe ohne Unterschrift abschließen</button></>}</div>}
    <Modal isOpen={signature} onClose={() => setSignature(false)} title="Case-Übergabe unterschreiben" size="lg"><SignatureCanvas onConfirm={value => { setSignature(false); void finish(value) }} onCancel={() => setSignature(false)} /></Modal>
    {protocol && <div className="handoverTab"><HandoverReport protocol={protocol} projectName={projectName} sessionKey={`${scope.sessionId}:${protocol.session.id}`} /></div>}
  </section>
}
