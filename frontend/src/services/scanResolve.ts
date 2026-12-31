import { api } from './api'
import type { AuthSession } from './authSession'
import { object, uuid } from './equipmentWire'
import { shopFailure } from './shop'

/** Eigenes Gerät und Leihgerät eines Partners können denselben Code tragen. */
export interface ScanCandidate { id: string; name: string; origin: string; loan: boolean }
export type ChooseDevice = (candidates: ScanCandidate[]) => Promise<string | null>
export type CodeKind = 'barcode' | 'rfid' | 'serial'

const unwrap = (value: unknown) => object(value) && 'data' in value ? value.data : value
const isCandidate = (value: unknown): value is ScanCandidate => object(value) && uuid(value.id) && typeof value.name === 'string' && typeof value.origin === 'string' && typeof value.loan === 'boolean'

function candidatesOf(error: unknown): ScanCandidate[] {
  const { status, code, details } = shopFailure(error)
  if (status !== 409 || code !== 'SCAN_AMBIGUOUS' || !object(details) || !Array.isArray(details.candidates)) return []
  return details.candidates.filter(isCandidate)
}

/** Gerät zu einem Code; trifft er mehrere, entscheidet choose. */
export async function resolveCode(code: string, kind: CodeKind, scope: AuthSession, choose: ChooseDevice, projectId?: string): Promise<unknown> {
  try {
    return unwrap((await api.get<unknown>(`/api/v1/scan/resolve/${encodeURIComponent(code)}`, { params: { kind, project_id: projectId }, authSession: scope })).data)
  } catch (error) {
    const candidates = candidatesOf(error)
    if (candidates.length === 0) throw error
    const id = await choose(candidates)
    if (!id) throw new Error('Es wurde kein Gerät ausgewählt. Bitte erneut scannen.')
    return unwrap((await api.get<unknown>(`/api/v1/equipment/${id}`, { authSession: scope })).data)
  }
}

/** Codes eines Leihgeräts stehen getrennt, damit sie nie mit eigenen verwechselt werden. */
export const hasCode = (device: Record<string, unknown>, kind: 'barcode' | 'rfid_tag', code: string) => device[kind] === code || object(device.loan) && device.loan[kind] === code
/** Name mit Herkunft für Projekt, Packliste und Ausdruck. */
export const deviceName = (device: Record<string, unknown>) => object(device.loan) && typeof device.loan.partner === 'string' ? loanName(String(device.name), device.loan.partner) : String(device.name)
export const loanName = (name: string, partner?: string | null) => partner ? `${name} (Leihgerät von ${partner})` : name
