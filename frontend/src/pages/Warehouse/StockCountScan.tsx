import { useRef, useState } from 'react'
import { useDeviceChoice } from '../../components/DeviceChoice/DeviceChoice'
import { useScanFocus } from '../../hooks/useScanFocus'
import { resolveCode, type CodeKind } from '../../services/scanResolve'
import { captureAuthSession, assertAuthSession } from '../../services/authSession'
import { record } from '../../types/equipmentStock'
import type { CountEquipment } from '../../types/stockCounts'
import { uuid } from '../../services/locationStock'
import { rentalError } from '../../services/projectRental'
const LOANED = 'Das ist ein Leihgerät. Leihgeräte gehören nicht zur Inventur.'
export function StockCountScan({ disabled, select, equipment, offline }: { disabled: boolean; select: (id: string, name: string) => void; equipment: CountEquipment[]; offline: boolean }) {
  const input = useRef<HTMLInputElement>(null)
  const [kind, setKind] = useState<CodeKind>('barcode'), [value, setValue] = useState(''), [error, setError] = useState(''), [busy, setBusy] = useState(false), [hint, setHint] = useState('')
  const { choose, dialog } = useDeviceChoice()
  const refocus = useScanFocus(input, busy)
  return <>{dialog}<form className="countNoPrint" onSubmit={async e => {
    e.preventDefault(); if (busy || disabled || !value.trim()) return
    setBusy(true); setError(''); setHint(''); const scope = captureAuthSession()
    try {
      const code = value.trim(), matches = equipment.filter(row => kind === 'barcode' ? row.barcode === code : kind === 'rfid' && row.rfid?.rfid_tag?.trim().toUpperCase() === code.toUpperCase())
      if (matches.length > 1) throw new Error('Kennung ist im gespeicherten Zählumfang mehrdeutig. Equipment manuell auswählen.')
      if (matches.length === 1) { select(matches[0].equipment_id, matches[0].name); setHint('Aus gespeicherter Sollaufnahme ausgewählt. Kennungen können inzwischen geändert sein.') }
      else {
        if (offline) throw new Error('Kennung in der Arbeitskopie nicht eindeutig bekannt. Online prüfen oder Equipment manuell auswählen.')
        const result = await resolveCode(code, kind, scope, found => {
          const own = found.filter(device => !device.loan)
          if (!own.length) throw new Error(LOANED)
          return choose(own)
        })
        assertAuthSession(scope)
        if (!record(result) || !uuid(result.id) || result.tenant_id !== scope.tenantId || typeof result.name !== 'string') throw new Error('Kennung konnte nicht eindeutig aufgelöst werden.')
        if (result.loan) throw new Error(LOANED)
        select(result.id, result.name)
      }
      assertAuthSession(scope); setValue('')
    } catch (failure) { setError(rentalError(failure)) } finally { setBusy(false); refocus() }
  }}><fieldset disabled={disabled || busy}><legend>Equipment per Kennung auswählen</legend><div className="countFields"><label>Kennungstyp<select value={kind} onChange={e => setKind(e.target.value as CodeKind)}><option value="barcode">Barcode</option><option value="rfid">RFID</option><option value="serial">Seriennummer</option></select></label><label>Kennung scannen<input ref={input} value={value} onChange={e => setValue(e.target.value)} autoComplete="off" /></label></div><button disabled={!value.trim()}>Kennung prüfen</button><p>Ein Scan wählt Equipment aus. Die gezählten Gesamtmengen werden separat bestätigt; wiederholte Scans erhöhen keine Menge.</p>{hint && <p>{hint}</p>}</fieldset>{error && <p role="alert">{error}</p>}</form></>
}
