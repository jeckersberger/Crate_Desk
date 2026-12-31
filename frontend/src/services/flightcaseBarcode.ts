import axios from 'axios'
import { record } from '../types/equipmentStock'
import { uuid } from './locationStock'
import { assertFlightcaseOwner, type FlightcaseOwner } from './flightcaseStorage'
import type { CaseDraftRow } from './flightcaseDrafts'
import { deviceName, hasCode, resolveCode, type ChooseDevice } from './scanResolve'
export async function identifyCaseBarcode(scope: FlightcaseOwner, code: string, rows: CaseDraftRow[], choose: ChooseDevice) {
  assertFlightcaseOwner(scope)
  const matches = rows.filter(r => r.barcode === code)
  if (matches.length > 1) throw new Error('Barcode ist mehrdeutig. Artikel manuell auswählen.')
  if (matches.length === 1) return { row: matches[0], hint: `${matches[0].name} anhand der Arbeitskopie erkannt. Menge separat eintragen.` }
  try {
    const raw = await resolveCode(code, 'barcode', scope, choose)
    assertFlightcaseOwner(scope)
    if (!record(raw) || !uuid(raw.id) || raw.tenant_id !== scope.tenantId || typeof raw.name !== 'string' || !raw.name.trim() || !hasCode(raw, 'barcode', code)) throw new Error('Barcode-Antwort gehört nicht eindeutig zu diesem Artikel und Konto.')
    const name = deviceName(raw)
    return { row: { equipment_id: raw.id, name, barcode: code, quantity: '' }, hint: `${name} erkannt. Als zusätzliche Position ohne Menge erfasst.` }
  } catch (e) {
    assertFlightcaseOwner(scope)
    if (axios.isAxiosError(e) && (!e.response || e.response.status === 404 || e.response.status >= 500)) return { row: null, hint: 'Kennung nicht zugeordnet. Sie bleibt offen; offline ist keine vollständige Artikelsuche möglich.' }
    throw e
  }
}
