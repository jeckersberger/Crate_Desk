import { useEffect, useRef, useState } from 'react'
import { identifyCaseBarcode } from '../../services/flightcaseBarcode'
import { loadCaseDraft, newCaseDraft, saveCaseDraft, type CaseDraft } from '../../services/flightcaseDrafts'
import { assertFlightcaseOwner, type FlightcaseOwner } from '../../services/flightcaseStorage'
import { caseText, type CaseSnapshot } from '../../types/flightcases'
import { rentalError } from '../../services/projectRental'
import { FlightcaseEquipmentPicker } from './FlightcaseEquipmentPicker'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { useDeviceChoice } from '../../components/DeviceChoice/DeviceChoice'
import { useScanFocus } from '../../hooks/useScanFocus'
export function FlightcaseEditor({ scope, mode, snapshot, disabled, submit, cancel }: { scope: FlightcaseOwner; mode: CaseDraft['mode']; snapshot: CaseSnapshot | null; disabled: boolean; submit: (draft: CaseDraft) => Promise<void>; cancel: () => void }) {
  const [draft, setDraft] = useState<CaseDraft | null>(null), [error, setError] = useState(''), [confirmed, setConfirmed] = useState(false), [code, setCode] = useState(''), [scanHint, setScanHint] = useState(''), [selected, setSelected] = useState('')
  const input = useRef<HTMLInputElement>(null), initial = useRef(snapshot)
  const { choose, dialog } = useDeviceChoice()
  const [scanBusy, setScanBusy] = useState(false), [confirmReset, setConfirmReset] = useState(false)
  const refocus = useScanFocus(input, scanBusy)
  disabled = disabled || scanBusy
  const id = snapshot?.case.id || ''
  useEffect(() => { let alive = true; void loadCaseDraft(scope, mode, id).then(saved => { assertFlightcaseOwner(scope); if (alive) setDraft(saved || saveCaseDraft(scope, newCaseDraft(mode, initial.current), true)) }).catch(e => { if (alive) setError(rentalError(e)) }); return () => { alive = false } }, [scope, mode, id])
  function update(next: CaseDraft) { try { assertFlightcaseOwner(scope); setDraft(saveCaseDraft(scope, { ...next, saved_at: draft!.saved_at })); setError(''); setConfirmed(false) } catch (e) { setError(rentalError(e)) } }
  if (!draft) return <section className="countPanel">{error ? <p role="alert">{error}</p> : <p>Lokaler Entwurf wird geladen…</p>}<button onClick={cancel}>Schließen</button></section>
  const check = mode === 'check', frozen = draft.snapshot, stale = snapshot && frozen && snapshot.sha256 !== frozen.sha256
  const invalid = draft.rows.some(r => r.quantity !== '' && (!/^\d+$/.test(r.quantity) || Number(r.quantity) > 1000000 || !check && Number(r.quantity) < 1)) || !check && (draft.rows.some(r => !r.quantity) || !caseText(draft.name.trim(), 255, true) || !caseText(draft.barcode.trim(), 255, true) || !caseText(draft.description, 2000)) || !caseText(draft.notes, 2000)
  return <section className="countPanel countNoPrint" aria-label={check ? 'Inhaltsprüfung' : 'Inhaltsvorlage bearbeiten'}><header><div><h2>{check ? `Inhalt prüfen · ${draft.name}` : snapshot ? 'Inhaltsvorlage bearbeiten' : 'Flightcase anlegen'}</h2><p>{check ? 'Mengen manuell zählen. Leer bedeutet ungezählt; 0 bedeutet tatsächlich nicht vorhanden.' : 'Sollinhalt festlegen. Mengen gelten für dieses Flightcase, ohne Bestandsbuchung.'}</p></div><button disabled={disabled} onClick={cancel}>Entwurf schließen</button></header>
    <p className="countMuted">Lokal gespeichert {new Date(draft.saved_at).toLocaleString('de-DE')}{frozen ? ` · Vorlagenstand ${frozen.case.revision}` : ''}. Änderungen bleiben auf diesem Gerät.</p>
    {dialog}
    {stale && <p role="alert">Die Inhaltsvorlage wurde inzwischen geändert. Dieser Entwurf behält seinen ursprünglichen Sollstand. Vor dem Senden prüfen oder bewusst neu beginnen.</p>}{error && <p role="alert">{error}</p>}
    {!check && <div className="countFields"><label>Flightcase-Bezeichnung<input disabled={disabled} value={draft.name} maxLength={255} onChange={e => update({ ...draft, name: e.target.value })} /></label><label>Flightcase-Barcode<input disabled={disabled} value={draft.barcode} maxLength={255} onChange={e => update({ ...draft, barcode: e.target.value })} /></label><label>Beschreibung<textarea disabled={disabled} value={draft.description} maxLength={2000} onChange={e => update({ ...draft, description: e.target.value })} /></label></div>}
    {check && <form onSubmit={async e => {
      e.preventDefault(); if (disabled || !code.trim() || draft.observations.length >= 1000) return
      setScanBusy(true)
      try {
        const value = code.trim(), result = await identifyCaseBarcode(scope, value, draft.rows, choose), match = result.row
        assertFlightcaseOwner(scope)
        const extra = match && !draft.rows.some(r => r.equipment_id === match.equipment_id)
        if (extra && draft.rows.length >= 500) throw new Error('Höchstens 500 Artikel. Zusätzliche Kennung kann noch nicht übernommen werden.')
        const next = { ...draft, rows: extra ? [...draft.rows, match] : draft.rows, observations: [...draft.observations, { kind: 'barcode' as const, value, equipment_id: match?.equipment_id || null }] }
        setDraft(saveCaseDraft(scope, next)); setConfirmed(false); setSelected(match?.equipment_id || ''); setScanHint(result.hint); setCode(''); setError('')
      } catch (err) { setError(rentalError(err)) } finally { setScanBusy(false); refocus() }
    }}><label>Artikel-Barcode scannen<input ref={input} disabled={disabled} maxLength={255} value={code} onChange={e => setCode(e.target.value)} autoComplete="off" /></label><button disabled={disabled || !code.trim() || draft.observations.length >= 1000}>Barcode erfassen</button><p>{scanHint || 'Ein Scan identifiziert einen Artikel. Er erhöht keine Menge; auch wiederholte Scans nicht.'}</p></form>}    <h3>{draft.rows.length} / 500 Artikel</h3><div className="countTable"><table><thead><tr><th>Artikel</th>{check && <th>Soll</th>}<th>{check ? 'Gezählt' : 'Sollmenge'}</th>{check && <th>Abgleich</th>}<th /></tr></thead><tbody>{draft.rows.map(row => { const expected = frozen?.items.find(i => i.equipment_id === row.equipment_id)?.quantity || 0, difference = Number(row.quantity) - expected; return <tr key={row.equipment_id} className={selected === row.equipment_id ? 'countSelected' : ''}><td>{row.name}<small className="countArticleCode">{row.barcode || row.equipment_id.slice(0, 8)}</small></td>{check && <td>{expected}</td>}<td><input type="number" inputMode="numeric" min={check ? 0 : 1} max={1000000} step={1} disabled={disabled} aria-label={`${check ? 'Gezählt' : 'Sollmenge'} ${row.name}`} value={row.quantity} onChange={e => { if (/^\d{0,7}$/.test(e.target.value)) update({ ...draft, rows: draft.rows.map(r => r.equipment_id === row.equipment_id ? { ...r, quantity: e.target.value } : r) }) }} /></td>{check && <td>{row.quantity === '' ? 'Nicht gezählt' : difference === 0 ? 'Stimmt' : difference < 0 ? `${-difference} fehlen` : `${difference} zusätzlich`}</td>}<td>{(!check || !frozen?.items.some(i => i.equipment_id === row.equipment_id)) && <button disabled={disabled || check && draft.observations.some(o => o.equipment_id === row.equipment_id)} title={check && draft.observations.some(o => o.equipment_id === row.equipment_id) ? 'Zuerst die zugehörige Kennung entfernen.' : undefined} aria-label={`${row.name} entfernen`} onClick={() => update({ ...draft, rows: draft.rows.filter(r => r.equipment_id !== row.equipment_id) })}>Entfernen</button>}</td></tr> })}</tbody></table></div>
    {!draft.rows.length && <p>Keine Artikel enthalten. Eine leere Vorlage kann keine vollständige Inhaltsprüfung bestätigen.</p>}
    <FlightcaseEquipmentPicker disabled={disabled} selected={draft.rows.map(r => r.equipment_id)} add={row => update({ ...draft, rows: [...draft.rows, { equipment_id: row.id, name: row.name, barcode: row.barcode, quantity: check ? '' : '1' }] })} />
    {check && <><label>Bemerkung zur Prüfung<textarea disabled={disabled} value={draft.notes} maxLength={2000} onChange={e => update({ ...draft, notes: e.target.value })} /></label>{draft.observations.length > 0 && <details open={draft.observations.some(o => !o.equipment_id)}><summary>Erfasste Kennungen ({draft.observations.length})</summary>{draft.observations.map((o, i) => <p key={i}>{o.value} · {o.equipment_id ? 'Zugeordnet' : 'Nicht zugeordnet'} <button disabled={disabled} onClick={() => update({ ...draft, observations: draft.observations.filter((_, index) => index !== i) })}>Kennung {i + 1} entfernen</button></p>)}</details>}</>}
    {invalid && <p role="alert">Eingaben prüfen: Textlängen beachten; Mengen als ganze Zahlen bis 1.000.000, Sollmengen mindestens 1.</p>}
    <label className="countCheck"><input type="checkbox" checked={confirmed} disabled={disabled || invalid} onChange={e => setConfirmed(e.target.checked)} />{check ? 'Gezählte Mengen und offene Positionen geprüft. Unveränderlichen Bericht speichern.' : 'Bezeichnung, Barcode und Sollmengen geprüft.'}</label>
    <div className="countActions"><button className="countPrimary" disabled={disabled || invalid || !confirmed} onClick={() => void submit(draft).catch(e => setError(rentalError(e)))}>{check ? 'Prüfbericht verbindlich speichern' : 'Inhaltsvorlage speichern'}</button><button disabled={disabled} onClick={() => setConfirmReset(true)}>Entwurf verwerfen und neu beginnen</button></div>
    <ConfirmationDialog isOpen={confirmReset} title="Lokalen Entwurf verwerfen" confirmLabel="Entwurf neu beginnen" danger onClose={() => setConfirmReset(false)} onConfirm={() => { setConfirmReset(false); update(newCaseDraft(mode, snapshot)) }}>
      <p>Der lokale Entwurf wird verworfen. Anschließend beginnt die Bearbeitung mit dem aktuell angezeigten Vorlagenstand.</p>
    </ConfirmationDialog>
  </section>
}
