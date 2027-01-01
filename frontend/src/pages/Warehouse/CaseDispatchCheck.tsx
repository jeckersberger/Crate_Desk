import axios from 'axios'
import { useRef, useState } from 'react'
import { useDeviceChoice } from '../../components/DeviceChoice/DeviceChoice'
import { useScanFocus } from '../../hooks/useScanFocus'
import { hasCode, resolveCode } from '../../services/scanResolve'
import { record } from '../../types/equipmentStock'
import { caseCanonical, parseCaseObservation } from '../../types/flightcases'
import { parseCaseDispatch, requirementLabels, type CaseDispatch, type DispatchMeasured } from '../../types/caseDispatch'
import { uuid } from '../../services/locationStock'
import { assertDispatchOwner, type DispatchOwner } from '../../services/caseDispatchStorage'
import { caseDispatchCommands } from '../../services/caseDispatchCommands'
import { rentalError } from '../../services/projectRental'
import { useDispatchDraft } from './useDispatchDraft'
import type { CaseObservation } from '../../types/flightcases'
export function CaseDispatchCheck({ scope, dispatch, disabled, run }: { scope: DispatchOwner; dispatch: CaseDispatch; disabled: boolean; run: (work: () => ReturnType<typeof caseDispatchCommands.send>) => Promise<void> }) {
  const initial = { before: dispatch, measurements: dispatch.snapshot.items.map(i => { const measured = dispatch.check?.measurements.find(m => m.equipment_id === i.equipment_id)?.quantity; return { equipment_id: i.equipment_id, quantity: measured == null ? '' : String(measured) } }), observations: dispatch.check?.observations || [] as CaseObservation[] }
  const parse = (v: unknown): typeof initial => {
    if (!record(v) || !Array.isArray(v.measurements) || !Array.isArray(v.observations) || v.observations.length > 1000) throw new Error('Lokale Inhaltsprüfung ist ungültig.')
    const before = parseCaseDispatch(v.before, scope.tenantId!, dispatch.id)
    if (v.measurements.length !== before.snapshot.items.length || new Set(v.measurements.map(m => m.equipment_id)).size !== v.measurements.length || v.measurements.some(m => !record(m) || !before.snapshot.items.some(i => i.equipment_id === m.equipment_id) || typeof m.quantity !== 'string' || !/^\d{0,7}$/.test(m.quantity) || Number(m.quantity) > 1000000)) throw new Error('Lokale Zählmengen passen nicht zum Case.')
    v.observations.forEach(parseCaseObservation); return { before, measurements: v.measurements as typeof initial.measurements, observations: v.observations as CaseObservation[] }
  }
  const { draft, change, saving, error, restart, guard } = useDispatchDraft(scope, `draft:check:${dispatch.id}`, initial, parse)
  const [code, setCode] = useState(''), [kind, setKind] = useState<'barcode' | 'rfid'>('barcode'), [scanError, setScanError] = useState(''), [busy, setBusy] = useState(false), input = useRef<HTMLInputElement>(null)
  const { choose, dialog } = useDeviceChoice()
  const refocus = useScanFocus(input, busy)
  const inCase = (id: string) => draft.before.snapshot.items.some(item => item.equipment_id === id)
  const stale = draft.before.revision !== dispatch.revision || caseCanonical(draft.before.snapshot) !== caseCanonical(dispatch.snapshot)
  async function identify() {
    if (busy || disabled || draft.observations.length >= 1000) return; setBusy(true); setScanError('')
    try {
      const value = kind === 'rfid' ? code.trim().toUpperCase() : code.trim(); if (!value || value.length > 255) throw new Error('Kennung prüfen.')
      let observation: CaseObservation = { kind, value, equipment_id: null }
      try {
        const raw = await resolveCode(value, kind, scope, found => { const packed = found.filter(device => inCase(device.id)); return choose(packed.length ? packed : found) }); assertDispatchOwner(scope)
        if (!record(raw) || raw.tenant_id !== scope.tenantId || !uuid(raw.id) || !hasCode(raw, kind === 'rfid' ? 'rfid_tag' : 'barcode', value) || kind === 'rfid' && !Number.isSafeInteger(raw.rfid_revision)) throw new Error('Kennung wurde nicht eindeutig bestätigt.')
        observation = { kind, value, equipment_id: raw.id, ...(kind === 'rfid' ? { rfid_revision: Number(raw.rfid_revision) } : {}) }
      } catch (e) {
        if (!axios.isAxiosError(e) || e.response && e.response.status !== 404 && e.response.status < 500) throw e
        if (!e.response || e.response.status >= 500) {
          const matches = draft.before.snapshot.items.filter(i => kind === 'barcode' ? i.barcode === value : i.rfid.rfid_tag === value)
          if (matches.length === 1) observation = { kind, value, equipment_id: matches[0].equipment_id, ...(kind === 'rfid' ? { rfid_revision: matches[0].rfid.rfid_revision } : {}) }
        }
      }
      if (await change({ ...draft, observations: [...draft.observations, observation] })) setCode('')
    } catch (e) { setScanError(rentalError(e)) } finally { setBusy(false); refocus() }
  }
  return <section className="countPanel"><h2>Inhalt für diese Ausgabe prüfen</h2><p>Gebundene Mengen mit dem tatsächlichen Inhalt abgleichen. Leer bleibt ungezählt; 0 bedeutet nicht vorhanden. Ein Scan identifiziert, er zählt keine Stücke.</p>
    {dialog}{(error || scanError) && <p role="alert">{error || scanError}</p>}{stale && <p role="alert"><button disabled={disabled} onClick={() => void restart()}>Mit aktuellem Stand neu beginnen</button> Die Ausgabe wurde geändert. Diesen Entwurf nicht auf einen neuen Stand übertragen; Prüfung bewusst neu beginnen.</p>}
    <form className="countActions" onSubmit={e => { e.preventDefault(); void identify() }}><label>Kennungstyp<select disabled={disabled || busy} value={kind} onChange={e => setKind(e.target.value as typeof kind)}><option value="barcode">Barcode</option><option value="rfid">RFID</option></select></label><label>Case-Inhalt scannen<input ref={input} value={code} disabled={disabled || busy} maxLength={255} onChange={e => setCode(e.target.value)} /></label><button disabled={disabled || busy || !code.trim()}>Kennung erfassen</button></form>
    <div className="countTable"><table><thead><tr><th>Artikel</th><th>Regel</th><th>Soll</th><th>Gebunden</th><th>Gezählt</th></tr></thead><tbody>{draft.before.snapshot.items.map(i => <tr key={i.equipment_id}><td>{i.name}</td><td>{requirementLabels[draft.before.policy.items.find(p => p.equipment_id === i.equipment_id)?.requirement_level || 'mandatory']}</td><td>{i.quantity}</td><td>{draft.before.lines.find(l => l.equipment_id === i.equipment_id)?.quantity || 0}</td><td><input type="number" min="0" max="1000000" aria-label={`Gezählt ${i.name}`} disabled={disabled || busy} value={draft.measurements.find(m => m.equipment_id === i.equipment_id)?.quantity || ''} onChange={e => { if (/^\d{0,7}$/.test(e.target.value)) change({ ...draft, measurements: draft.measurements.map(m => m.equipment_id === i.equipment_id ? { ...m, quantity: e.target.value } : m) }) }} /></td></tr>)}</tbody></table></div>
    {draft.observations.length > 0 && <details open><summary>Erfasste Kennungen ({draft.observations.length})</summary>{draft.observations.map((o, n) => <p key={n}>{o.value} · {draft.before.snapshot.items.find(i => i.equipment_id === o.equipment_id)?.name || (o.equipment_id ? 'Zusätzlicher Artikel' : 'Nicht zugeordnet')} <button disabled={disabled || busy} onClick={() => change({ ...draft, observations: draft.observations.filter((_, i) => i !== n) })}>Kennung {n + 1} entfernen</button></p>)}</details>}
    <button disabled={disabled || busy || saving > 0 || !!error || stale} onClick={() => void run(() => caseDispatchCommands.send(scope, { action: 'check', target: dispatch.id, before: draft.before, snapshot: null, policy: null, stocks: [], draft: guard() }, { action: 'check', expected_revision: draft.before.revision, measurements: draft.measurements.map(m => ({ equipment_id: m.equipment_id, quantity: m.quantity === '' ? null : Number(m.quantity) })) as DispatchMeasured[], observations: draft.observations }))}>Inhaltsprüfung verbindlich speichern</button>
  </section>
}
