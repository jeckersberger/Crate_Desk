import { useState } from 'react'
import { countStorageKey, stockCounts } from '../../services/stockCounts'
import { browserStorage } from '../../services/localBrowserStorage'
import { cellKey, type CountDetail, type CountResult } from '../../types/stockCounts'
import type { StockLocation } from '../../services/locationStock'
import { StockCountInclude } from './StockCountInclude'
import { StockCountScan } from './StockCountScan'
type Draft = { available: string; blocked: string; notes: string }
type Drafts = { revision: number; rows: Record<string, Draft> }
const valid = (s: string) => /^\d+$/.test(s) && Number.isSafeInteger(Number(s)) && Number(s) <= 2147483647
export function StockCountEditor({ detail, catalog, disabled, measurementDisabled, offline, draftDisabled, manager, writable, run }: { detail: CountDetail; catalog: StockLocation[]; disabled: boolean; measurementDisabled: boolean; offline: boolean; draftDisabled: boolean; manager: boolean; writable: boolean; run: (fn: () => Promise<CountResult | null>) => Promise<boolean> }) {
  const key = countStorageKey(`draft:${detail.check.id}`)
  const [storageError, setStorageError] = useState('')
  const [drafts, setDrafts] = useState<Drafts>(() => { try {
    const saved = browserStorage().getItem(key); if (!saved) return { revision: detail.check.revision, rows: {} }
    const parsed = JSON.parse(saved) as Drafts
    if (!Number.isSafeInteger(parsed.revision) || !parsed.rows || typeof parsed.rows !== 'object') throw new Error('invalid')
    for (const [id, row] of Object.entries(parsed.rows)) { if (!row || typeof row.available !== 'string' || typeof row.blocked !== 'string' || typeof row.notes !== 'string') throw new Error('invalid'); const line = detail.lines.find(l => cellKey(l) === id); if (line && valid(row.available) && valid(row.blocked) && Number(row.available) === line.measured_available && Number(row.blocked) === line.measured_blocked && row.notes === line.notes) delete parsed.rows[id] }
    return parsed
  } catch { return { revision: -1, rows: {} } } })
  const [filter, setFilter] = useState(''), [picked, setPicked] = useState<{ id: string; name: string } | null>(null)
  const [reason, setReason] = useState(''), [confirmed, setConfirmed] = useState(false), [cancelConfirmed, setCancelConfirmed] = useState(false)
  const [actionEquipment, setActionEquipment] = useState('')
  const open = detail.check.status === 'in_progress', keys = Object.keys(drafts.rows), stale = keys.length > 0 && drafts.revision !== detail.check.revision
  const location = (id: string | null) => id === null ? 'Nicht zugeordnet' : catalog.find(l => l.id === id)?.code || id
  const name = (id: string) => detail.equipment.find(e => e.equipment_id === id)?.name || id
  function persist(next: Drafts) { try { browserStorage().setItem(key, JSON.stringify(next)); setDrafts(next); setStorageError('') } catch { setStorageError('Entwurf konnte nicht lokal gespeichert werden. Bitte Browser-Speicher prüfen.') } }
  function update(id: string, change: Partial<Draft>) {
    const line = detail.lines.find(r => cellKey(r) === id)!
    const old = drafts.rows[id] || { available: line.measured_available === null ? '' : String(line.measured_available), blocked: line.measured_blocked === null ? '' : String(line.measured_blocked), notes: line.notes }
    persist({ revision: keys.length ? drafts.revision : detail.check.revision, rows: { ...drafts.rows, [id]: { ...old, ...change } } }); setConfirmed(false)
  }
  const filtered = detail.lines.filter(row => !filter || `${name(row.equipment_id)} ${location(row.location_id)} ${detail.equipment.find(e => e.equipment_id === row.equipment_id)?.barcode}`.toLowerCase().includes(filter.toLowerCase()))
  const canSave = keys.length > 0 && !stale && keys.every(id => valid(drafts.rows[id].available) && valid(drafts.rows[id].blocked) && detail.lines.some(l => cellKey(l) === id))
  const dirty = keys.length > 0
  const changed = detail.equipment.filter(e => e.current_stock_revision !== e.baseline.stock_revision)
  return <>
    {open && changed.length > 0 && <p role="alert">Physischer Bestand seit Sollaufnahme geändert: {changed.map(e => e.name).join(', ')}. Betroffenes Equipment erneut zählen, bevor die Inventur abgeschlossen wird.</p>}
    {open && writable && <StockCountScan disabled={draftDisabled} equipment={detail.equipment} offline={offline} select={(id, label) => { setPicked({ id, name: label }); if (detail.equipment.some(e => e.equipment_id === id)) { setFilter(name(id)); setActionEquipment(id) } }} />}
    {picked && <p>{picked.name} {detail.equipment.some(e => e.equipment_id === picked.id) ? '– passende Zählpositionen ausgewählt.' : <>ist noch nicht im Zählumfang. {manager && open && <button disabled={disabled || dirty} onClick={() => void run(() => stockCounts.command(detail, 'include_equipment', { equipment_id: picked.id }))}>Equipment ausdrücklich aufnehmen</button>}</>}</p>}
    {storageError && <p role="alert">{storageError}</p>}{drafts.revision === -1 && <p role="alert">Gespeicherter Entwurf ist beschädigt. Bitte prüfen und ausdrücklich verwerfen.</p>}
    {stale && <p role="alert">Die Inventur wurde seit diesem lokalen Entwurf geändert. Mengen vor dem Übernehmen erneut prüfen.</p>}
    {(dirty || drafts.revision === -1) && <div className="countActions countNoPrint"><p>{keys.length} lokale Entwürfe · noch nicht auf dem Server bestätigt</p><button disabled={disabled} onClick={() => persist({ revision: detail.check.revision, rows: {} })}>Lokale Entwürfe verwerfen</button>{stale && <button disabled={disabled} onClick={() => persist({ ...drafts, revision: detail.check.revision })}>Geprüfte Entwürfe auf aktuellen Stand übernehmen</button>}</div>}
    <label className="countNoPrint">Zählpositionen filtern<input value={filter} onChange={e => setFilter(e.target.value)} /></label>
    <div className="countTable"><table><thead><tr><th>Equipment / Lagerort</th><th>Soll einsatzbereit</th><th>Soll gesperrt</th><th>Gezählt einsatzbereit</th><th>Gezählt gesperrt</th><th>Differenz E / G</th><th>Notiz / Stand</th></tr></thead><tbody>{filtered.map(row => {
      const id = cellKey(row), draft = drafts.rows[id], av = draft?.available ?? (row.measured_available === null ? '' : String(row.measured_available)), bl = draft?.blocked ?? (row.measured_blocked === null ? '' : String(row.measured_blocked))
      return <tr key={id} className={picked?.id === row.equipment_id ? 'countSelected' : ''}><td><strong>{name(row.equipment_id)}</strong><br />{location(row.location_id)}<br /><small>{detail.equipment.find(e => e.equipment_id === row.equipment_id)?.barcode}</small></td><td>{row.expected_available}</td><td>{row.expected_blocked}</td>
        <td>{open && writable ? <input aria-label={`Einsatzbereit ${name(row.equipment_id)} ${location(row.location_id)}`} type="number" min={0} step={1} value={av} disabled={draftDisabled} placeholder="ungezählt" onChange={e => update(id, { available: e.target.value })} /> : row.measured_available ?? 'Nicht gezählt'}</td>
        <td>{open && writable ? <input aria-label={`Gesperrt ${name(row.equipment_id)} ${location(row.location_id)}`} type="number" min={0} step={1} value={bl} disabled={draftDisabled} placeholder="ungezählt" onChange={e => update(id, { blocked: e.target.value })} /> : row.measured_blocked ?? 'Nicht gezählt'}</td>
        <td className="countDifference">{valid(av) && valid(bl) ? `${Number(av) - row.expected_available} / ${Number(bl) - row.expected_blocked}` : 'Noch nicht gezählt'}</td><td>{open && writable ? <input aria-label={`Zählnotiz ${name(row.equipment_id)} ${location(row.location_id)}`} type="text" value={draft?.notes ?? row.notes} disabled={draftDisabled} onChange={e => update(id, { notes: e.target.value })} /> : row.notes}<br /><small>{draft ? 'Lokaler Entwurf' : row.recorded_at ? `Gespeichert ${new Date(row.recorded_at).toLocaleString('de-DE')}` : 'Offen'}</small></td></tr>
    })}</tbody></table></div>
    {open && writable && <button className="countPrimary countNoPrint" disabled={measurementDisabled || !canSave} onClick={() => void run(async () => { const result = await stockCounts.measure(detail, keys.map(id => { const line = detail.lines.find(l => cellKey(l) === id)!; return { equipment_id: line.equipment_id, location_id: line.location_id, measured_available: Number(drafts.rows[id].available), measured_blocked: Number(drafts.rows[id].blocked), notes: drafts.rows[id].notes } })); persist({ revision: result?.check.revision || detail.check.revision, rows: {} }); return result })}>Zählwerte speichern ({keys.length})</button>}
    {open && manager && <StockCountInclude existing={detail.equipment.map(e => e.equipment_id)} disabled={disabled || dirty} include={equipment_id => void run(() => stockCounts.command(detail, 'include_equipment', { equipment_id }))} />}
    {open && manager && <details className="countNoPrint"><summary>Equipment neu zählen oder Inventur abschließen</summary><fieldset disabled={disabled || dirty}><legend>Änderungen bewusst bestätigen</legend>
      <label>Equipment für erneute Zählung<select value={actionEquipment} onChange={e => setActionEquipment(e.target.value)}><option value="">Equipment auswählen</option>{detail.equipment.map(e => <option key={e.equipment_id} value={e.equipment_id}>{e.name}</option>)}</select></label><p>Erneute Zählung übernimmt den aktuellen Bestand als neuen Sollstand und löscht alle Zählwerte dieses Equipments in dieser Inventur.</p><button disabled={!actionEquipment} onClick={() => void run(() => stockCounts.command(detail, 'recount_equipment', { equipment_id: actionEquipment }))}>Equipment erneut zählen</button>
      <label>Abschlussgrund<textarea required value={reason} onChange={e => { setReason(e.target.value); setConfirmed(false) }} /></label><label className="countCheck"><input type="checkbox" checked={confirmed} onChange={e => setConfirmed(e.target.checked)} />Ich habe alle Zählwerte und Differenzen geprüft. Die bestätigten Mengen sollen den Bestand im Zählumfang ersetzen.</label><p>{detail.check.line_count - detail.check.measured_line_count} Positionen noch ungezählt. Änderungen am physischen Bestand seit Zählbeginn verhindern den Abschluss und erfordern eine erneute Zählung.</p><div className="countActions"><button className="countPrimary" disabled={changed.length > 0 || !reason.trim() || !confirmed || detail.check.measured_line_count !== detail.check.line_count} onClick={() => void run(() => stockCounts.command(detail, 'complete', { reason: reason.trim() }))}>Geprüfte Inventur abschließen</button><label className="countCheck"><input type="checkbox" checked={cancelConfirmed} onChange={e => setCancelConfirmed(e.target.checked)} />Inventur ohne Bestandsübernahme abbrechen</label><button disabled={!reason.trim() || !cancelConfirmed} onClick={() => void run(() => stockCounts.command(detail, 'cancel', { reason: reason.trim() }))}>Inventur abbrechen</button></div>
    </fieldset></details>}
    {detail.completion && <section><h3>Gespeicherter Abschlussbeleg</h3><p>{new Date(detail.completion.accepted_at).toLocaleString('de-DE')} · Benutzer {detail.completion.actor_id}<br />{detail.completion.reason}<br />Buchung {detail.completion.operation_id}</p><div className="countTable"><table><thead><tr><th>Equipment</th><th>Einsatzbereit vorher → nachher</th><th>Gesperrt vorher → nachher</th><th>Ausgegeben</th><th>Im Transport</th></tr></thead><tbody>{detail.completion.changes.map(c => <tr key={c.equipment_id}><td>{name(c.equipment_id)}</td><td>{c.before.quantity_available} → {c.after.quantity_available}</td><td>{c.before.quantity_blocked} → {c.after.quantity_blocked}</td><td>{c.after.quantity_outstanding}</td><td>{c.after.quantity_in_transit}</td></tr>)}</tbody></table></div></section>}
  </>
}
